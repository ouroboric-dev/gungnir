// Package starter renders a product's starter files (compose.yaml, Makefile, .env.example, its dev container) from
// a realm's templates and a Model of the product (change product-starter-files). The model is plain, resolved
// data: a template needs no pack knowledge and holds no logic beyond ranging over it. Odin builds the model from
// umbrella.yaml and the packs; a realm's test builds a fixture one to render its own templates.
package starter

import (
	"cmp"
	"fmt"
	"io/fs"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Model is what a starter template sees. Every list is in the order Check names, so a render is byte-deterministic.
type Model struct {
	Project        string    // the product's name, such as "Example Studio"
	ComposeVersion string    // the Docker Compose version (2.x.y) the files need: the runtime pack's compose_version
	Services       []Service // the runtime realm's services, by name
	Leaves         []Leaf    // the product's leaves, by Dir
	Secrets        []string  // the names of the keys `make up` generates, sorted
}

// Service is one service of the runtime realm, with its local block folded in.
type Service struct {
	Name        string
	Image       string       // pinned by digest
	Ports       []int        // the ports it listens on, sorted
	Env         []Var        // the pack's env with the local block's env over it, by name; a value MAY name a secret as ${NAME}
	Entrypoint  []string     // the local block's entrypoint, or none
	Command     []string     // the local block's command, or the pack's when the block has none
	Volumes     []Volume     // the local block's named volumes, in the pack's order
	Healthcheck *Healthcheck // the local block's healthcheck, or nil
	Secrets     []string     // the secrets the service reads, sorted; each is in Model.Secrets
}

// Var is one environment variable of a service.
type Var struct {
	Name  string
	Value string
}

// Volume is a named volume and the absolute path it mounts at.
type Volume struct {
	Name string
	Path string
}

// Healthcheck is how a local run knows a service is up.
type Healthcheck struct {
	Test     []string
	Interval string
	Timeout  string
	Retries  int
}

// Leaf is one leaf of the product, as its compose service and its make targets need it.
type Leaf struct {
	Dir      string    // the leaf's folder from the umbrella, slash-separated, such as "repos/api"
	Service  string    // its compose service name, such as "api"
	Realm    string    // the build realm that provides it, such as "helheim-go"
	Port     int       // the port it listens on in its container; 0, none
	HostPort int       // the host port it is published on; 0, not published
	Image    string    // its dev container's image, by digest: `make lint` and `make test` run in it
	Lint     string    // the command `make lint` runs in the leaf's folder (leaf.make.lint)
	Test     string    // the command `make test` runs in the leaf's folder (leaf.make.test)
	Needs    []string  // the services of Model.Services it needs, sorted
	Consumes []LeafRef // the leaves it consumes, by Dir
	Settings []Setting // its runtime settings, resolved, by name
}

// LeafRef names a leaf the leaf consumes, by its folder and its compose service.
type LeafRef struct {
	Dir     string
	Service string
}

// Setting is one runtime setting of a leaf. Value is the setting's text, already expanded; a secret has none, and
// its value comes from .env under its Name.
type Setting struct {
	Name   string
	Value  string
	Secret bool
}

// NewService folds a runtime pack's service and its local block into a Service. It sorts what Check needs sorted.
func NewService(name string, s schema.PackService) Service {
	env := maps.Clone(s.Env)
	if env == nil {
		env = map[string]string{}
	}
	out := Service{Name: name, Image: s.Image, Ports: sortedCopy(s.Ports), Command: slices.Clone(s.Command)}
	if l := s.Local; l != nil {
		maps.Copy(env, l.Env)
		out.Entrypoint = slices.Clone(l.Entrypoint)
		if len(l.Command) > 0 {
			out.Command = slices.Clone(l.Command)
		}
		for _, v := range l.Volumes {
			out.Volumes = append(out.Volumes, Volume(v))
		}
		if h := l.Healthcheck; h != nil {
			out.Healthcheck = &Healthcheck{Test: slices.Clone(h.Test), Interval: h.Interval, Timeout: h.Timeout, Retries: h.Retries}
		}
		out.Secrets = sortedCopy(l.Secrets)
	}
	for _, k := range slices.Sorted(maps.Keys(env)) {
		out.Env = append(out.Env, Var{Name: k, Value: env[k]})
	}
	return out
}

// NewSetting resolves a build realm's setting: host and port are those of the service it needs or the leaf it
// consumes, and are ignored for a fixed value or a secret.
func NewSetting(name string, s schema.PackSetting, host string, port int) Setting {
	return Setting{Name: name, Value: s.Expand(host, port), Secret: s.Form() == schema.SettingSecret}
}

func sortedCopy[T cmp.Ordered](s []T) []T {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

var (
	composeVersionRE = regexp.MustCompile(`^2\.[0-9]+\.[0-9]+$`)
	nameRE           = regexp.MustCompile(`^[a-z0-9][a-z0-9_.-]*$`)
	volumeNameRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	envNameRE        = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

	// The fields a template prints raw, into YAML, a Makefile or a shell line, take only these characters; a value
	// that may hold anything (a setting, a command, an env value) is printed through json, shell or makeEscape.
	imageRE       = regexp.MustCompile(`^[a-z0-9][a-z0-9./_-]*(:[A-Za-z0-9._-]+)?@sha256:[0-9a-f]{64}$`)
	durationRE    = regexp.MustCompile(`^[0-9a-z.]+$`)
	varNameRE     = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	pathSegmentRE = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// Check reports the first way the model breaks what a template may rely on: a project name of one line; a
// compose version 2.x.y; services, leaves, settings, needs, consumed leaves, env and secrets each strictly in order
// (so none twice); one name space for services and leaves; every leaf inside the umbrella, with a realm, a dev
// image and both make commands; every field a template prints raw (folders, images, realm, service, volume and
// env names, healthcheck timings, volume paths) of safe characters only; a secret declared in Secrets wherever it
// is read; every need a service and every consumed leaf a leaf of the model; no named volume or published host
// port used twice. Render calls it first.
func (m Model) Check() error {
	if m.Project == "" || strings.ContainsAny(m.Project, "\r\n") {
		return fmt.Errorf("starter: the project must be named, on one line: %q", m.Project)
	}
	if !composeVersionRE.MatchString(m.ComposeVersion) {
		return fmt.Errorf("starter: the compose version %q is not 2.x.y", m.ComposeVersion)
	}
	secrets := map[string]bool{}
	for i, s := range m.Secrets {
		if !envNameRE.MatchString(s) {
			return fmt.Errorf("starter: the secret name %q is not an upper-case variable name", s)
		}
		if err := inOrder("secrets", m.Secrets, i, "secret"); err != nil {
			return err
		}
		secrets[s] = true
	}
	names := map[string]bool{} // services and leaves share compose's one name space
	volumes := map[string]bool{}
	for i, s := range m.Services {
		if err := s.check(secrets, volumes); err != nil {
			return err
		}
		if names[s.Name] {
			return fmt.Errorf("starter: the model names the service %q twice", s.Name)
		}
		if i > 0 && m.Services[i-1].Name > s.Name {
			return fmt.Errorf("starter: the services are not in order by name: %s comes after %s", s.Name, m.Services[i-1].Name)
		}
		names[s.Name] = true
	}
	services := maps.Clone(names)
	leaves := map[string]string{} // Dir to Service
	for i, l := range m.Leaves {
		if err := l.check(secrets, services); err != nil {
			return err
		}
		if names[l.Service] {
			return fmt.Errorf("starter: the model names the service %q twice", l.Service)
		}
		if i > 0 && m.Leaves[i-1].Dir >= l.Dir {
			return fmt.Errorf("starter: the leaves are not in order by folder: %s comes after %s", l.Dir, m.Leaves[i-1].Dir)
		}
		names[l.Service] = true
		leaves[l.Dir] = l.Service
	}
	hostPorts := map[int]bool{}
	for _, l := range m.Leaves {
		for _, c := range l.Consumes {
			if c.Dir == l.Dir {
				return fmt.Errorf("starter: leaf %s consumes itself", l.Dir)
			}
			svc, ok := leaves[c.Dir]
			if !ok {
				return fmt.Errorf("starter: leaf %s consumes %s, which is no leaf of the model", l.Dir, c.Dir)
			}
			if svc != c.Service {
				return fmt.Errorf("starter: leaf %s consumes %s as the service %q, and that leaf's service is %q", l.Dir, c.Dir, c.Service, svc)
			}
		}
		if l.HostPort != 0 {
			if hostPorts[l.HostPort] {
				return fmt.Errorf("starter: the model publishes the host port %d twice", l.HostPort)
			}
			hostPorts[l.HostPort] = true
		}
	}
	return nil
}

func (s Service) check(secrets, volumes map[string]bool) error {
	if !nameRE.MatchString(s.Name) {
		return fmt.Errorf("starter: the service name %q is not a compose service name", s.Name)
	}
	if s.Image == "" {
		return fmt.Errorf("starter: service %s has no image", s.Name)
	}
	if !imageRE.MatchString(s.Image) {
		return fmt.Errorf("starter: service %s: the image %q is not a reference pinned by digest (name@sha256:<64 hex>, starting with a letter or digit)", s.Name, s.Image)
	}
	if h := s.Healthcheck; h != nil {
		for _, d := range []struct{ what, v string }{{"interval", h.Interval}, {"timeout", h.Timeout}} {
			if d.v != "" && !durationRE.MatchString(d.v) {
				return fmt.Errorf("starter: service %s: the healthcheck %s %q is not a duration such as 2s or 1m30s", s.Name, d.what, d.v)
			}
		}
	}
	for i, v := range s.Env {
		if !varNameRE.MatchString(v.Name) {
			return fmt.Errorf("starter: service %s: the env name %q is not a variable name ([A-Za-z_][A-Za-z0-9_]*)", s.Name, v.Name)
		}
		if i > 0 && s.Env[i-1].Name >= v.Name {
			return fmt.Errorf("starter: service %s: its env is not in order by name, or names %s twice", s.Name, v.Name)
		}
	}
	for _, v := range s.Volumes {
		if !volumeNameRE.MatchString(v.Name) {
			return fmt.Errorf("starter: service %s: the volume name %q is not a compose volume name", s.Name, v.Name)
		}
		if !strings.HasPrefix(v.Path, "/") || !safeSegments(v.Path[1:]) {
			return fmt.Errorf("starter: service %s: volume %s must mount at an absolute path of segments of [A-Za-z0-9._-], with no . or .. segment, not %q", s.Name, v.Name, v.Path)
		}
		if volumes[v.Name] {
			return fmt.Errorf("starter: the model names the volume %q twice", v.Name)
		}
		volumes[v.Name] = true
	}
	for i, sec := range s.Secrets {
		if !secrets[sec] {
			return fmt.Errorf("starter: service %s reads the secret %s, which is not in the model's secrets", s.Name, sec)
		}
		if err := inOrder("service "+s.Name+": secrets", s.Secrets, i, "secret"); err != nil {
			return err
		}
	}
	return nil
}

func (l Leaf) check(secrets, services map[string]bool) error {
	if !safeSegments(l.Dir) {
		return fmt.Errorf("starter: the leaf folder %q is outside the umbrella or unsafe: it must be a relative path of segments of [A-Za-z0-9._-] joined by /, with no . or .. segment", l.Dir)
	}
	if !nameRE.MatchString(l.Service) {
		return fmt.Errorf("starter: leaf %s: the service name %q is not a compose service name", l.Dir, l.Service)
	}
	switch {
	case l.Realm == "":
		return fmt.Errorf("starter: leaf %s names no realm", l.Dir)
	case !nameRE.MatchString(l.Realm):
		return fmt.Errorf("starter: leaf %s: the realm %q is not a realm name ([a-z0-9][a-z0-9._-]*)", l.Dir, l.Realm)
	case l.Image == "":
		return fmt.Errorf("starter: leaf %s has no dev container image", l.Dir)
	case !imageRE.MatchString(l.Image):
		return fmt.Errorf("starter: leaf %s: the dev image %q is not a reference pinned by digest (name@sha256:<64 hex>, starting with a letter or digit)", l.Dir, l.Image)
	case strings.TrimSpace(l.Lint) == "":
		return fmt.Errorf("starter: leaf %s has no make lint command", l.Dir)
	case strings.TrimSpace(l.Test) == "":
		return fmt.Errorf("starter: leaf %s has no make test command", l.Dir)
	case l.Port < 0 || l.Port > 65535:
		return fmt.Errorf("starter: leaf %s: port %d is out of range", l.Dir, l.Port)
	case l.HostPort < 0 || l.HostPort > 65535:
		return fmt.Errorf("starter: leaf %s: host port %d is out of range", l.Dir, l.HostPort)
	case l.HostPort != 0 && l.Port == 0:
		return fmt.Errorf("starter: leaf %s publishes host port %d but listens on no port", l.Dir, l.HostPort)
	}
	for i, n := range l.Needs {
		if !services[n] {
			return fmt.Errorf("starter: leaf %s needs %q, which is no service of the model", l.Dir, n)
		}
		if err := inOrder("leaf "+l.Dir+": needs", l.Needs, i, "need"); err != nil {
			return err
		}
	}
	for i, c := range l.Consumes {
		if i > 0 && l.Consumes[i-1].Dir >= c.Dir {
			return fmt.Errorf("starter: leaf %s: the leaves it consumes are not in order by folder, or name %s twice", l.Dir, c.Dir)
		}
	}
	for i, s := range l.Settings {
		if !envNameRE.MatchString(s.Name) {
			return fmt.Errorf("starter: leaf %s: the setting name %q is not an upper-case variable name", l.Dir, s.Name)
		}
		if i > 0 && l.Settings[i-1].Name == s.Name {
			return fmt.Errorf("starter: leaf %s names the setting %s twice", l.Dir, s.Name)
		}
		if i > 0 && l.Settings[i-1].Name > s.Name {
			return fmt.Errorf("starter: leaf %s: its settings are not in order by name: %s comes after %s", l.Dir, s.Name, l.Settings[i-1].Name)
		}
		if s.Secret && s.Value != "" {
			return fmt.Errorf("starter: leaf %s: setting %s is a secret and has a value; a secret's value comes from .env", l.Dir, s.Name)
		}
		if s.Secret && !secrets[s.Name] {
			return fmt.Errorf("starter: leaf %s: the secret setting %s is not in the model's secrets", l.Dir, s.Name)
		}
	}
	return nil
}

// inOrder refuses list[i] when it does not come strictly after list[i-1].
func inOrder[T cmp.Ordered](what string, list []T, i int, one string) error {
	if i > 0 && list[i-1] >= list[i] {
		return fmt.Errorf("starter: %s are not in order, or name a %s twice: %v comes after %v", what, one, list[i], list[i-1])
	}
	return nil
}

// safeSegments reports whether p is a relative slash path whose every segment is of [A-Za-z0-9._-] and none is .
// or ..: a path a template may print raw into YAML, a Makefile or a shell line.
func safeSegments(p string) bool {
	for _, seg := range strings.Split(p, "/") {
		if seg == "." || seg == ".." || !pathSegmentRE.MatchString(seg) {
			return false
		}
	}
	return true
}

// insideUmbrella reports whether p is a path strictly below the umbrella's root: relative, slash-separated, clean,
// with no "..", no backslash and not the root itself.
func insideUmbrella(p string) bool {
	return p != "." && fs.ValidPath(p) && !strings.Contains(p, `\`)
}
