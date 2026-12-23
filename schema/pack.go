package schema

import (
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ouroboric-dev/gungnir"
)

// Pack is a realm's pack.yaml (spec §9.4).
type Pack struct {
	Name    string              `yaml:"name"`
	Version string              `yaml:"version"`
	Graph   string              `yaml:"graph"`   // relative to the pack; empty for a realm that offers no graph
	Roles   map[string]PackRole `yaml:"roles"`   // default roles; factory.yaml's roles are used from Phase 1
	Checks  map[string][]string `yaml:"checks"`  // check commands: merge and pointer nodes run them from Phase 2
	Leaves  map[string]PackLeaf `yaml:"leaves"`  // the default leaves of the graph, by path relative to the project
	Sandbox *PackSandbox        `yaml:"sandbox"` // the realm's stack layer and the hosts its commands reach (spec §6.1)

	// Leaf is what a build realm offers every leaf it provides, under the same names in every realm
	// (change realm-leaf-naming): a template, an implementer prompt and the leaf's checks. The graph
	// names these roles, and Odin looks each one up in the realm of the task's leaf.
	Leaf *PackRecipe `yaml:"leaf"`
	// Services are the containers a sandbox of a leaf of this realm starts beside the work container,
	// and the sandbox of each leaf that consumes it (spec §6.1, §9.2).
	Services map[string]PackService `yaml:"services"`
	// Routing sets what a routing index must score on the project's bench before it ships (spec §8.3).
	// A pack without the block ships its indexes unmeasured.
	Routing *PackRouting `yaml:"routing"`
	// Product is how a runtime realm starts the product it builds. A pack without the block has no
	// product start.
	Product *PackProduct `yaml:"product"`
	// Needs are the services the leaves of a build realm need (names in gungnir.Needs): the runtime realm
	// of the project must provide each.
	Needs []string `yaml:"needs"`
	// Provides maps each need a runtime realm meets to the name of one of its Services.
	Provides map[string]string `yaml:"provides"`
	// DesignInput says that a run of this graph pack needs a design input: a folder in the shape of a company's
	// identity (spec §4.1). Only a pack with a graph may set it.
	DesignInput bool `yaml:"design_input"`
	// Scenarios is how a build realm runs the scenarios of a graph with scenarios (change
	// binding-contract-and-scenarios). Nil, the realm runs none.
	Scenarios *PackScenarios `yaml:"scenarios"`
	// ComposeVersion is the Docker Compose version (2.x.y) the files of a runtime realm's product need.
	// A build realm's pack has none.
	ComposeVersion string `yaml:"compose_version"`
	// Settings are the runtime settings of the leaf of a build realm, by name (PORT): each is a fixed value, a
	// value wired from a service of Needs, a value wired from a leaf the leaf consumes, or a generated secret.
	// A runtime realm's pack has none.
	Settings map[string]PackSetting `yaml:"settings"`
}

// Standalone returns the pack as a standalone leaf sees it: the pack itself when its leaf has no standalone block,
// else a copy that takes the block's template, needs, settings, make and check ladder, and the block's commands over
// the pack's checks. Where the block names no make or ladder, those of leaf stand. The copy shares no map, slice or
// pointer with the pack, and the pack is not changed.
func (p *Pack) Standalone() *Pack {
	if p.Leaf == nil || p.Leaf.Standalone == nil {
		return p
	}
	v := deepCopy(p)
	r := v.Leaf
	s := r.Standalone
	r.Standalone = nil
	v.Needs = s.Needs
	v.Settings = s.Settings
	if v.Settings == nil {
		v.Settings = map[string]PackSetting{}
	}
	if v.Checks == nil {
		v.Checks = make(map[string][]string, len(s.Commands))
	}
	maps.Copy(v.Checks, s.Commands)
	r.Template = s.Template
	if s.Make != nil {
		r.Make = s.Make
	}
	if len(s.Checks) > 0 {
		r.Checks = s.Checks
	}
	return v
}

// deepCopy returns a copy of v that shares no map, slice or pointer with it, whatever fields v gains. v's structs
// have exported fields only, and hold no cycle.
func deepCopy[T any](v T) T {
	out := reflect.New(reflect.TypeFor[T]()).Elem()
	copyInto(out, reflect.ValueOf(v))
	return out.Interface().(T)
}

func copyInto(dst, src reflect.Value) {
	switch src.Kind() {
	case reflect.Pointer:
		if !src.IsNil() {
			dst.Set(reflect.New(src.Type().Elem()))
			copyInto(dst.Elem(), src.Elem())
		}
	case reflect.Struct:
		for i := range src.NumField() {
			copyInto(dst.Field(i), src.Field(i))
		}
	case reflect.Slice:
		if !src.IsNil() {
			dst.Set(reflect.MakeSlice(src.Type(), src.Len(), src.Len()))
			for i := range src.Len() {
				copyInto(dst.Index(i), src.Index(i))
			}
		}
	case reflect.Map:
		if !src.IsNil() {
			dst.Set(reflect.MakeMapWithSize(src.Type(), src.Len()))
			for it := src.MapRange(); it.Next(); {
				val := reflect.New(src.Type().Elem()).Elem()
				copyInto(val, it.Value())
				dst.SetMapIndex(it.Key(), val)
			}
		}
	default:
		dst.Set(src)
	}
}

// SettingForm is which of the four forms a PackSetting takes.
type SettingForm string

// The four forms of a setting.
const (
	SettingValue    SettingForm = "value"    // a fixed value
	SettingNeed     SettingForm = "need"     // wired from a service the realm needs
	SettingConsumes SettingForm = "consumes" // wired from a leaf the leaf consumes
	SettingSecret   SettingForm = "secret"   // a secret the local run generates
)

// PackSetting is one runtime setting of a build realm's leaf, in exactly one of four forms:
// {value}, {need, format}, {consumes, format} or {secret: true}.
type PackSetting struct {
	Value    string `yaml:"value"`    // a fixed value
	Need     string `yaml:"need"`     // one of the pack's needs; its service's host and port fill Format
	Consumes string `yaml:"consumes"` // the directory name of a leaf the leaf consumes; its host and port fill Format
	Format   string `yaml:"format"`   // with need or consumes: a pattern whose only placeholders are {host} and {port}
	Secret   bool   `yaml:"secret"`   // a generated secret
}

// Form reports which form the setting takes. A setting LoadPack accepted has exactly one.
func (s PackSetting) Form() SettingForm {
	switch {
	case s.Need != "":
		return SettingNeed
	case s.Consumes != "":
		return SettingConsumes
	case s.Secret:
		return SettingSecret
	}
	return SettingValue
}

// Expand returns the setting's text: Format with {host} and {port} filled for a wired setting, and Value for a
// fixed one. A secret has no text here and gives "".
func (s PackSetting) Expand(host string, port int) string {
	switch s.Form() {
	case SettingNeed, SettingConsumes:
		return strings.NewReplacer("{host}", host, "{port}", strconv.Itoa(port)).Replace(s.Format)
	case SettingValue:
		return s.Value
	}
	return ""
}

var (
	placeholderRE  = regexp.MustCompile(`\{[^{}]*\}`)
	oneCommandLine = regexp.MustCompile(`^[^\n\r]*\S[^\n\r]*$`)
)

// check refuses a format with a placeholder other than {host} and {port}, or a brace that is none.
func (s PackSetting) check(file, name string) error {
	if s.Format == "" {
		return nil
	}
	rest := s.Format
	for _, m := range placeholderRE.FindAllString(s.Format, -1) {
		if m != "{host}" && m != "{port}" {
			return fmt.Errorf("%s: settings.%s.format has the placeholder %s; only {host} and {port} are allowed", file, name, m)
		}
		rest = strings.Replace(rest, m, "", 1)
	}
	if strings.ContainsAny(rest, "{}") {
		return fmt.Errorf("%s: settings.%s.format has a brace that is no placeholder; only {host} and {port} are allowed", file, name)
	}
	return nil
}

// PackMake is the make block of a leaf recipe: the commands `make lint` and `make test` run in the leaf's folder,
// each one shell command line.
type PackMake struct {
	Lint string `yaml:"lint"`
	Test string `yaml:"test"`
}

// PackScenarios is the scenarios block of a build realm: the acceptance check that runs the scenarios, on the realm's
// acceptance stack, and the file of the step patterns every step of a scenario must match, which Odin gives the
// scenarios step as its input scenario_steps.
type PackScenarios struct {
	Check []string `yaml:"check"` // the command, as a check of the pack's checks is
	Steps string   `yaml:"steps"` // the step patterns file, relative to the pack (ParseStepPatterns)
}

// StepPatterns reads the realm's step patterns file; dir is the realm's folder.
func (s *PackScenarios) StepPatterns(dir string) ([]StepPattern, error) {
	data, err := os.ReadFile(filepath.Join(dir, s.Steps))
	if err != nil {
		return nil, err
	}
	return ParseStepPatterns(string(data))
}

// Provider returns the service of this pack that meets the need, and false when the pack provides none.
func (p *Pack) Provider(need string) (gungnir.Service, bool) {
	name, ok := p.Provides[need]
	if !ok {
		return gungnir.Service{}, false
	}
	for _, s := range p.ServiceList() {
		if s.Name == name {
			return s, true
		}
	}
	return gungnir.Service{}, false
}

// PackProduct is the product block of a runtime realm's pack.
type PackProduct struct {
	Start string `yaml:"start"` // the product start script, a regular file of the pack; Odin copies it to the project's root
}

// HoldsRecipe reports whether the pack is a build recipe as well as, or instead of, a graph: it has checks,
// a leaf recipe, default leaves, a sandbox or services. A graph pack that holds one serves the leaves that
// pin no realm; a pack of a graph alone (and its routing block) does not.
func (p *Pack) HoldsRecipe() bool {
	return len(p.Checks) > 0 || p.Leaf != nil || len(p.Leaves) > 0 || p.Sandbox != nil || len(p.Services) > 0
}

// DefaultBenchPath is where a project keeps its routing bench, from the project root.
const DefaultBenchPath = ".ygg/routing-bench.yaml"

// PackRouting is the routing block of a graph pack: the right-first score an index needs to ship.
type PackRouting struct {
	Threshold float64 `yaml:"threshold"` // above 0 and at most 1: the share of the bench's questions the index answers right first
	Bench     string  `yaml:"bench"`     // the bench file, from the project root; DefaultBenchPath when empty
}

// BenchPath returns the bench file, from the project root.
func (r *PackRouting) BenchPath() string {
	if r.Bench == "" {
		return DefaultBenchPath
	}
	return r.Bench
}

// PackRecipe is the contract of a build realm: how to make a leaf, what to tell its implementer, and
// the checks that decide a task in it is done.
type PackRecipe struct {
	Description string   `yaml:"description"`  // the new repo's description
	Template    string   `yaml:"template"`     // the leaf's template directory, relative to the pack
	FirstCommit []string `yaml:"first_commit"` // files of the template that make the repo's first commit, such as its licence
	Implementer string   `yaml:"implementer"`  // the implementer's prompt file, relative to the pack
	Checks      []string `yaml:"checks"`       // the check ladder, by name: each is defined in the pack's checks
	Captures    string   `yaml:"captures"`     // the check of Checks that photographs screens, when the leaf has a user interface (spec §9.4)
	Renders     string   `yaml:"renders"`      // the check of the pack's checks that draws prototype pages, for the rendered check of a UI design; no rung of Checks, and only with UI; empty, the realm draws nothing
	UI          bool     `yaml:"ui"`           // the leaf has a user interface: it gets the design input's copy (spec §9.4)
	// Contract is the contract file the leaf owns, relative to the leaf and a file of its template, such as
	// openapi.yaml: the file a leaf that consumes this one copies (change contract-input). Empty, it owns none.
	Contract string `yaml:"contract"`
	// ContractCopy says where the leaf keeps its copy of the contract of a leaf it consumes, and which check of its
	// ladder compares the two. Nil, it keeps none.
	ContractCopy *PackContractCopy `yaml:"contract_copy"`
	// Make is the commands a product's `make lint` and `make test` run in the leaf's folder. Nil, the recipe names none.
	Make *PackMake `yaml:"make"`
	// Standalone is the leaf as it is when it consumes no other leaf. Nil, the leaf has no standalone form.
	Standalone *PackStandalone `yaml:"standalone"`
}

// PackStandalone is the leaf as it is when it consumes no other leaf.
type PackStandalone struct {
	Template string                 `yaml:"template"` // the standalone leaf's template directory, relative to the pack
	Needs    []string               `yaml:"needs"`    // the services the standalone leaf needs
	Settings map[string]PackSetting `yaml:"settings"` // the runtime settings of the standalone leaf
	Make     *PackMake              `yaml:"make"`     // the commands a product's `make lint` and `make test` run in the standalone leaf
	Checks   []string               `yaml:"checks"`   // the check ladder of the standalone leaf, by name
	Commands map[string][]string    `yaml:"commands"` // the commands of the checks the standalone leaf runs in place of the pack's, by check name
}

// PackContractCopy is the copy a leaf keeps of the contract of a leaf it consumes (change contract-input). Odin gives
// the session the consumed leaf's contract as the input api_contract, and writes it into the leaf for the length of
// Check alone, naming it in YGG_API_CONTRACT, so the check compares the copy with it.
type PackContractCopy struct {
	Path  string `yaml:"path"`  // the copy, relative to the leaf and a file of its template
	Check string `yaml:"check"` // the check of leaf.checks that compares the copy with the consumed leaf's contract
}

// PackService is a container a sandbox starts beside the work container.
type PackService struct {
	Image string            `yaml:"image"` // pinned by digest
	Env   map[string]string `yaml:"env"`   // made-up development values
	Ports []int             `yaml:"ports"` // the TCP ports the work container may reach
	// Command replaces the image's own command, as an argument vector: for an image that does nothing
	// without one.
	Command []string `yaml:"command"`
	// Local is what a local run (`make up`) needs and a sandbox does not. A sandbox ignores it, and
	// ServiceList leaves it out, so the `$` rule above does not apply to it.
	Local *PackLocal `yaml:"local"`
}

// PackLocal is the optional local block of a service of a runtime realm's pack.
type PackLocal struct {
	Volumes     []PackVolume      `yaml:"volumes"`     // named volumes and where they mount
	Healthcheck *PackHealthcheck  `yaml:"healthcheck"` // how the run knows the service is up
	Entrypoint  []string          `yaml:"entrypoint"`  // an argument vector; MAY hold $
	Command     []string          `yaml:"command"`     // an argument vector; MAY hold $
	Secrets     []string          `yaml:"secrets"`     // names of the secrets the local run generates
	Env         map[string]string `yaml:"env"`         // values MAY name a declared secret as ${NAME}
}

// PackVolume is a named volume and the path it mounts at in the service.
type PackVolume struct {
	Name string `yaml:"name"`
	Path string `yaml:"path"`
}

// PackHealthcheck is a service's healthcheck: the command and its timings.
type PackHealthcheck struct {
	Test     []string `yaml:"test"`
	Interval string   `yaml:"interval"`
	Timeout  string   `yaml:"timeout"`
	Retries  int      `yaml:"retries"`
}

var (
	secretRefRE = regexp.MustCompile(`\$\{([^}]*)\}`)
)

// check refuses a local block a compose file could not be made from.
func (l *PackLocal) check(file, svc string) error {
	vols := map[string]bool{}
	for _, v := range l.Volumes {
		if vols[v.Name] {
			return fmt.Errorf("%s: services.%s.local.volumes names %q twice", file, svc, v.Name)
		}
		vols[v.Name] = true
		if !path.IsAbs(v.Path) {
			return fmt.Errorf("%s: services.%s.local.volumes %q: path %q must be absolute", file, svc, v.Name, v.Path)
		}
	}
	secrets := map[string]bool{}
	for _, s := range l.Secrets {
		if secrets[s] {
			return fmt.Errorf("%s: services.%s.local.secrets names %q twice", file, svc, s)
		}
		secrets[s] = true
	}
	for _, k := range sortedKeys(l.Env) {
		for _, m := range secretRefRE.FindAllStringSubmatch(l.Env[k], -1) {
			if !secrets[m[1]] {
				return fmt.Errorf("%s: services.%s.local.env %s names ${%s}, which is not in local.secrets", file, svc, k, m[1])
			}
		}
	}
	return nil
}

func (p *Pack) leafMake() *PackMake {
	if p.Leaf == nil {
		return nil
	}
	return p.Leaf.Make
}

// ServiceList returns the pack's services for a sandbox spec, sorted by name.
func (p *Pack) ServiceList() []gungnir.Service {
	var out []gungnir.Service
	for _, name := range sortedKeys(p.Services) {
		v := p.Services[name]
		out = append(out, gungnir.Service{Name: name, Image: v.Image, Env: v.Env, Ports: v.Ports, Command: v.Command})
	}
	return out
}

// PackSandbox is what a realm adds to its leaves' sandboxes: its stack layer, in one of two forms (a
// digest-pinned image, or a build context in the realm), and the hosts its commands reach.
type PackSandbox struct {
	Stack  string   `yaml:"stack"`  // the stack layer's image, pinned by digest
	Build  string   `yaml:"build"`  // or the folder of the realm that holds the stack's Containerfile and the check scripts it bakes in
	Target string   `yaml:"target"` // with build: the stage of the Containerfile this stack is; empty is its last stage
	Egress []string `yaml:"egress"` // host names, such as package registries, opened on port 443 beside the model APIs
	// Acceptance is the stack of the sandbox that holds a snapshot of the whole project, where a pointer
	// move's acceptance checks run: a leaf realm's, in either form. It is empty for a realm that has none.
	Acceptance *PackStack `yaml:"acceptance"`
}

// PackLeaf is a leaf the realm creates when a project lacks it (spec §4.1).
type PackLeaf struct {
	Description string   `yaml:"description"`  // the new repo's description
	Template    string   `yaml:"template"`     // the leaf's template directory, relative to the pack
	FirstCommit []string `yaml:"first_commit"` // files of the template that make the repo's first commit, such as its licence
}

// PackRole is a realm's default agent and model for a role.
type PackRole struct {
	Agent string `yaml:"agent"`
	Model string `yaml:"model"`
}

// checkStandalone checks the standalone block of the leaf recipe: the leaf owns no contract, and its template is a
// directory of the realm that holds the files of first_commit.
func (p *Pack) checkStandalone(file, dir string) error {
	r, s := p.Leaf, p.Leaf.Standalone
	if r.Contract != "" {
		return fmt.Errorf("%s: leaf.standalone cannot go with leaf.contract: a leaf whose contract others copy cannot be standalone", file)
	}
	ok := filepath.IsLocal(s.Template)
	if ok {
		st, err := os.Stat(filepath.Join(dir, s.Template))
		ok = err == nil && st.IsDir()
	}
	if !ok {
		return fmt.Errorf("%s: leaf.standalone.template %q must be a directory inside the realm", file, s.Template)
	}
	for _, f := range r.FirstCommit {
		if st, err := os.Lstat(filepath.Join(dir, s.Template, f)); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("%s: leaf.standalone.template: leaf.first_commit file %s/%s must be a regular file", file, s.Template, f)
		}
	}
	return p.checkStandaloneShape(file)
}

// checkStandaloneShape checks what the standalone block holds beside its template: its needs, settings, make
// commands and check ladder, and that the ladder fits the leaf's captures, contract copy and renders.
func (p *Pack) checkStandaloneShape(file string) error {
	r, s := p.Leaf, p.Leaf.Standalone
	seenNeed := map[string]bool{}
	for _, n := range s.Needs {
		if !gungnir.ValidNeed(n) {
			return fmt.Errorf("%s: leaf.standalone.needs names %q, which is not a need (%s)", file, n, needNames())
		}
		if seenNeed[n] {
			return fmt.Errorf("%s: leaf.standalone.needs names %q twice", file, n)
		}
		seenNeed[n] = true
	}
	for _, name := range sortedKeys(s.Settings) {
		st := s.Settings[name]
		if err := st.check(file+": leaf.standalone", name); err != nil {
			return err
		}
		if st.Consumes != "" {
			return fmt.Errorf("%s: leaf.standalone.settings.%s has consumes: a standalone leaf consumes no leaf", file, name)
		}
		if st.Need != "" && !seenNeed[st.Need] {
			return fmt.Errorf("%s: leaf.standalone.settings.%s names need %q, which is not in leaf.standalone.needs", file, name, st.Need)
		}
	}
	if s.Make != nil {
		for _, c := range []struct{ what, cmd string }{{"lint", s.Make.Lint}, {"test", s.Make.Test}} {
			if !oneCommandLine.MatchString(c.cmd) {
				return fmt.Errorf("%s: leaf.standalone.make.%s must be one command line", file, c.what)
			}
		}
	}
	seenCheck := map[string]bool{}
	for _, c := range s.Checks {
		_, inPack := p.Checks[c]
		_, inCommands := s.Commands[c]
		if !inPack && !inCommands {
			return fmt.Errorf("%s: leaf.standalone.checks names %q, which neither the pack's checks nor leaf.standalone.commands define", file, c)
		}
		if seenCheck[c] {
			return fmt.Errorf("%s: leaf.standalone.checks names %q twice", file, c)
		}
		seenCheck[c] = true
	}
	ladder := s.Checks
	if len(ladder) == 0 {
		ladder = r.Checks
	}
	if r.Captures != "" && !slices.Contains(ladder, r.Captures) {
		return fmt.Errorf("%s: leaf.captures names %q, which is not in the standalone ladder", file, r.Captures)
	}
	if r.ContractCopy != nil && !slices.Contains(ladder, r.ContractCopy.Check) {
		return fmt.Errorf("%s: leaf.contract_copy.check names %q, which is not in the standalone ladder", file, r.ContractCopy.Check)
	}
	if r.Renders != "" && slices.Contains(ladder, r.Renders) {
		return fmt.Errorf("%s: leaf.renders names %q, which is in the standalone ladder: the check that draws prototype pages is not a rung of the ladder", file, r.Renders)
	}
	return nil
}

// checkRecipe checks the leaf recipe and the services: every path stays inside the realm and is there,
// every check the recipe names is defined, and the services are what a sandbox can start.
func (p *Pack) checkRecipe(file, dir string) error {
	if p.Leaf != nil && (len(p.Provides) > 0 || p.Product != nil) {
		return fmt.Errorf("%s: a runtime realm provides no leaf: leaf cannot go with provides or product", file)
	}
	if p.Sandbox != nil && (len(p.Provides) > 0 || p.Product != nil) {
		return fmt.Errorf("%s: a runtime realm provides no leaf and no stack: sandbox cannot go with provides or product", file)
	}
	if p.ComposeVersion != "" && (p.Leaf != nil || p.Sandbox != nil) {
		return fmt.Errorf("%s: compose_version belongs to a runtime realm, and this pack is a build realm's", file)
	}
	if len(p.Settings) > 0 && (len(p.Provides) > 0 || p.Product != nil || p.ComposeVersion != "") {
		return fmt.Errorf("%s: settings belongs to a build realm, and this pack provides services or a product", file)
	}
	for _, name := range sortedKeys(p.Settings) {
		st := p.Settings[name]
		if err := st.check(file, name); err != nil {
			return err
		}
		if st.Need != "" && !slices.Contains(p.Needs, st.Need) {
			return fmt.Errorf("%s: settings.%s names need %q, which is not in needs", file, name, st.Need)
		}
	}
	if m := p.leafMake(); m != nil {
		for _, c := range []struct{ what, cmd string }{{"lint", m.Lint}, {"test", m.Test}} {
			if !oneCommandLine.MatchString(c.cmd) {
				return fmt.Errorf("%s: leaf.make.%s must be one command line", file, c.what)
			}
		}
	}
	for _, name := range sortedKeys(p.Services) {
		if l := p.Services[name].Local; l != nil {
			if err := l.check(file, name); err != nil {
				return err
			}
		}
	}
	seenNeed := map[string]bool{}
	for _, n := range p.Needs {
		if !gungnir.ValidNeed(n) {
			return fmt.Errorf("%s: needs names %q, which is not a need (%s)", file, n, needNames())
		}
		if seenNeed[n] {
			return fmt.Errorf("%s: needs names %q twice", file, n)
		}
		seenNeed[n] = true
	}
	for _, need := range sortedKeys(p.Provides) {
		if !gungnir.ValidNeed(need) {
			return fmt.Errorf("%s: provides names %q, which is not a need (%s)", file, need, needNames())
		}
		if svc := p.Provides[need]; svc != need {
			return fmt.Errorf("%s: provides %s: service %q must be named %q; a need and its service share one name", file, need, svc, need)
		}
		if _, ok := p.Services[p.Provides[need]]; !ok {
			return fmt.Errorf("%s: provides %s: service %q is not defined under services", file, need, p.Provides[need])
		}
	}
	if r := p.Leaf; r != nil {
		for what, f := range map[string]string{"template": r.Template, "implementer": r.Implementer} {
			if !filepath.IsLocal(f) {
				return fmt.Errorf("%s: leaf.%s %q must be a path inside the realm", file, what, f)
			}
		}
		if st, err := os.Stat(filepath.Join(dir, r.Template)); err != nil || !st.IsDir() {
			return fmt.Errorf("%s: leaf.template %q must be a directory of the realm", file, r.Template)
		}
		if st, err := os.Lstat(filepath.Join(dir, r.Implementer)); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("%s: leaf.implementer %q must be a regular file of the realm", file, r.Implementer)
		}
		for _, f := range r.FirstCommit {
			if !filepath.IsLocal(f) {
				return fmt.Errorf("%s: leaf.first_commit file %q must be a path inside the template", file, f)
			}
			if st, err := os.Lstat(filepath.Join(dir, r.Template, f)); err != nil || !st.Mode().IsRegular() {
				return fmt.Errorf("%s: leaf.first_commit file %s/%s must be a regular file", file, r.Template, f)
			}
		}
		if err := r.checkContracts(file, dir); err != nil {
			return err
		}
		if r.Captures != "" && !slices.Contains(r.Checks, r.Captures) {
			return fmt.Errorf("%s: leaf.captures names %q, which is not in leaf.checks", file, r.Captures)
		}
		if r.Renders != "" {
			if _, ok := p.Checks[r.Renders]; !ok {
				return fmt.Errorf("%s: leaf.renders names %q, which the pack doesn't define under checks", file, r.Renders)
			}
			if slices.Contains(r.Checks, r.Renders) {
				return fmt.Errorf("%s: leaf.renders names %q, which is in leaf.checks: the check that draws prototype pages is not a rung of the ladder", file, r.Renders)
			}
			if !r.UI {
				return fmt.Errorf("%s: leaf.renders names %q, and leaf.ui is not true: only a leaf with a user interface draws prototype pages", file, r.Renders)
			}
		}
		seen := map[string]bool{}
		for _, c := range r.Checks {
			if _, ok := p.Checks[c]; !ok {
				return fmt.Errorf("%s: leaf.checks names %q, which the pack doesn't define under checks", file, c)
			}
			if seen[c] {
				return fmt.Errorf("%s: leaf.checks names %q twice", file, c)
			}
			seen[c] = true
		}
		if r.Standalone != nil {
			if err := p.checkStandalone(file, dir); err != nil {
				return err
			}
		}
	}
	if err := gungnir.ValidateServices(p.ServiceList()); err != nil {
		return fmt.Errorf("%s: services: %w", file, err)
	}
	return nil
}

// checkContracts checks the contract a leaf owns and the copy it keeps (change contract-input): each is a path inside
// the leaf and a regular file of the template, so a leaf made from it has the file; the copy's check is a rung of the
// ladder.
func (r *PackRecipe) checkContracts(file, dir string) error {
	inTemplate := func(what, f string) error {
		if !filepath.IsLocal(f) || filepath.ToSlash(f) != f {
			return fmt.Errorf("%s: leaf.%s %q must be a path inside the leaf", file, what, f)
		}
		if st, err := os.Lstat(filepath.Join(dir, r.Template, f)); err != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("%s: leaf.%s %q must be a regular file of the template %s", file, what, f, r.Template)
		}
		return nil
	}
	if r.Contract != "" {
		if err := inTemplate("contract", r.Contract); err != nil {
			return err
		}
	}
	if c := r.ContractCopy; c != nil {
		if err := inTemplate("contract_copy.path", c.Path); err != nil {
			return err
		}
		if !slices.Contains(r.Checks, c.Check) {
			return fmt.Errorf("%s: leaf.contract_copy.check names %q, which is not in leaf.checks", file, c.Check)
		}
	}
	return nil
}

// ScenarioStepsDir is where a realm keeps its step patterns file: with its checks, which the guardrails guard
// (YG-HV-01). A looser pattern weakens every scenario check, so the file changes only as a check does.
const ScenarioStepsDir = "devcontainer/checks/"

// regularUnlinked tells whether rel, a slash path inside dir, names a regular file that no link reaches: neither the
// file nor a folder on its way is a symbolic link, so the file is where its path says.
func regularUnlinked(dir, rel string) bool {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	full := filepath.Join(root, filepath.FromSlash(rel))
	real, err := filepath.EvalSymlinks(full)
	if err != nil || real != full {
		return false
	}
	st, err := os.Lstat(full)
	return err == nil && st.Mode().IsRegular()
}

// checkScenarios checks the scenarios block: the realm has a leaf recipe and an acceptance stack, where the check runs,
// and the step patterns file is a regular file under ScenarioStepsDir, reached through no link, whose every pattern is
// of the subset.
func (p *Pack) checkScenarios(file, dir string) error {
	s := p.Scenarios
	if s == nil {
		return nil
	}
	if p.Leaf == nil || p.Sandbox == nil || p.Sandbox.Acceptance == nil {
		return fmt.Errorf("%s: scenarios belongs to a build realm that has a leaf recipe and an acceptance stack, where its check runs", file)
	}
	if !strings.HasPrefix(s.Steps, ScenarioStepsDir) || path.Clean(s.Steps) != s.Steps || !filepath.IsLocal(s.Steps) {
		return fmt.Errorf("%s: scenarios.steps %q must be a path under %s of the realm, where the guarded checks are", file, s.Steps, ScenarioStepsDir)
	}
	if !regularUnlinked(dir, s.Steps) {
		return fmt.Errorf("%s: scenarios.steps %q must be a regular file of the realm, reached through no link", file, s.Steps)
	}
	if _, err := s.StepPatterns(dir); err != nil {
		return fmt.Errorf("%s: scenarios.steps %q: %w", file, s.Steps, err)
	}
	return nil
}

// LoadPack reads dir/pack.yaml. The graph and every template must stay inside dir, and every
// first-commit file must be a regular file inside its template.
func LoadPack(dir string) (*Pack, error) {
	file := filepath.Join(dir, "pack.yaml")
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	var p Pack
	if err := parseYAML(file, "pack.schema.json", data, &p); err != nil {
		return nil, err
	}
	if p.Graph != "" && !filepath.IsLocal(p.Graph) {
		return nil, fmt.Errorf("%s: graph %q must be a path inside the realm", file, p.Graph)
	}
	if p.DesignInput && p.Graph == "" {
		return nil, fmt.Errorf("%s: design_input belongs to a graph pack, and this pack names no graph", file)
	}
	if err := p.checkRecipe(file, dir); err != nil {
		return nil, err
	}
	if err := p.checkScenarios(file, dir); err != nil {
		return nil, err
	}
	if p.Product != nil {
		if !filepath.IsLocal(p.Product.Start) {
			return nil, fmt.Errorf("%s: product.start %q must be a path inside the realm", file, p.Product.Start)
		}
		if st, err := os.Lstat(filepath.Join(dir, p.Product.Start)); err != nil || !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s: product.start %q must be a regular file of the realm", file, p.Product.Start)
		}
	}
	if p.Routing != nil && !filepath.IsLocal(p.Routing.BenchPath()) {
		return nil, fmt.Errorf("%s: routing bench %q must be a path inside the project", file, p.Routing.BenchPath())
	}
	if p.Sandbox != nil {
		for _, st := range []PackStack{{Stack: p.Sandbox.Stack, Build: p.Sandbox.Build, Target: p.Sandbox.Target}, ptrOr(p.Sandbox.Acceptance)} {
			if st.Build != "" && !filepath.IsLocal(st.Build) {
				return nil, fmt.Errorf("%s: sandbox build %q must be a folder inside the realm", file, st.Build)
			}
			if st.Target != "" && st.Build == "" {
				return nil, fmt.Errorf("%s: sandbox target %q needs a build context; an image has no stages", file, st.Target)
			}
		}
		if _, err := p.StackRef(dir); err != nil {
			return nil, fmt.Errorf("%s: sandbox: %w", file, err)
		}
		if _, err := p.AcceptanceRef(dir); err != nil {
			return nil, fmt.Errorf("%s: sandbox acceptance: %w", file, err)
		}
		for _, h := range p.Sandbox.Egress {
			if !gungnir.ValidHost(h) {
				return nil, fmt.Errorf("%s: sandbox.egress %q is not a plain host name (no scheme, port, wildcard or address)", file, h)
			}
		}
	}
	for _, path := range sortedKeys(p.Leaves) {
		l := p.Leaves[path]
		if !filepath.IsLocal(l.Template) {
			return nil, fmt.Errorf("%s: leaf %s: template %q must be a path inside the realm", file, path, l.Template)
		}
		for _, f := range l.FirstCommit {
			if !filepath.IsLocal(f) {
				return nil, fmt.Errorf("%s: leaf %s: first-commit file %q must be a path inside the template", file, path, f)
			}
			st, err := os.Lstat(filepath.Join(dir, l.Template, f))
			if err != nil || !st.Mode().IsRegular() {
				return nil, fmt.Errorf("%s: leaf %s: first-commit file %s/%s must be a regular file", file, path, l.Template, f)
			}
		}
	}
	return &p, nil
}

func ptrOr(s *PackStack) PackStack {
	if s == nil {
		return PackStack{}
	}
	return *s
}

// needNames lists the names in gungnir.Needs, for a message.
func needNames() string {
	var names []string
	for _, n := range gungnir.Needs {
		names = append(names, n.Name)
	}
	return strings.Join(names, ", ")
}
