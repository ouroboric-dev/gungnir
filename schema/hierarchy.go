package schema

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	// GuardrailsFolder holds a repository's place in the tree of layers.
	GuardrailsFolder = ".ygg/guardrails"
	// HierarchyFile is the file that names the layer above a repository and the repositories below it.
	HierarchyFile = GuardrailsFolder + "/hierarchy.yaml"
)

// Hierarchy is a repository's hierarchy.yaml (change layers-resolve-show-check, R1): its place in the tree of layers.
type Hierarchy struct {
	Version  int       // 1
	Parent   *Address  // the layer directly above; nil at the top of a tree
	Children []Address // the repositories below that are not submodules; no repository twice
	Joining  []Joining // the children that are listed before they name this layer
	Hosts    []string  // the other hosts that a check from above may reach, each with a port or without
}

// Joining is one child that a layer lists before the child names the layer (R26).
type Joining struct {
	Repository Address
	Until      string // the last day, YYYY-MM-DD
}

// LoadHierarchy reads the hierarchy.yaml of the repository whose top is dir. A missing file wraps fs.ErrNotExist. A
// link, or anything but a regular file in regular folders, is refused and never counts as a missing file.
func LoadHierarchy(dir string) (*Hierarchy, error) {
	for _, folder := range []string{".ygg", GuardrailsFolder} {
		at := filepath.Join(dir, folder)
		info, err := os.Lstat(at)
		if err != nil {
			return nil, err
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("%s: not a regular folder", at)
		}
	}
	file := filepath.Join(dir, HierarchyFile)
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: not a regular file", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxStrictSize+1)) // the parser refuses the byte that is too many
	if err != nil {
		return nil, err
	}
	return ParseHierarchy(file, data)
}

// ParseHierarchy parses a hierarchy.yaml, as strict YAML.
func ParseHierarchy(file string, data []byte) (*Hierarchy, error) {
	doc, err := DecodeStrictYAML(file, data)
	if err != nil {
		return nil, err
	}
	if err := validate(file, "hierarchy.schema.json", doc); err != nil {
		return nil, err
	}
	var raw struct {
		Version  int      `yaml:"version"`
		Parent   *string  `yaml:"parent"`
		Children []string `yaml:"children"`
		Joining  []struct {
			Repository string `yaml:"repository"`
			Until      string `yaml:"until"`
		} `yaml:"joining"`
		Hosts []string `yaml:"hosts"`
	}
	if err := decodeStrict(file, data, &raw); err != nil {
		return nil, err
	}
	h := &Hierarchy{Version: raw.Version, Hosts: raw.Hosts}
	if raw.Parent != nil {
		a, err := ParseAddress(*raw.Parent)
		if err != nil {
			return nil, fmt.Errorf("%s: parent: %w", file, err)
		}
		h.Parent = &a
	}
	for i, s := range raw.Children {
		a, err := ParseAddress(s)
		if err != nil {
			return nil, fmt.Errorf("%s: children[%d]: %w", file, i, err)
		}
		for j, b := range h.Children {
			if a.Same(b) {
				return nil, fmt.Errorf("%s: children[%d]: the same repository as children[%d]", file, i, j)
			}
		}
		h.Children = append(h.Children, a)
	}
	for i, j := range raw.Joining {
		a, err := ParseAddress(j.Repository)
		if err != nil {
			return nil, fmt.Errorf("%s: joining[%d].repository: %w", file, i, err)
		}
		if _, err := time.Parse(time.DateOnly, j.Until); err != nil {
			return nil, fmt.Errorf("%s: joining[%d].until: not a day (YYYY-MM-DD)", file, i)
		}
		h.Joining = append(h.Joining, Joining{Repository: a, Until: j.Until})
	}
	seen := map[string]bool{}
	for i, host := range h.Hosts {
		if err := checkHost(host); err != nil {
			return nil, fmt.Errorf("%s: hosts[%d]: %w", file, i, err)
		}
		if seen[strings.ToLower(host)] {
			return nil, fmt.Errorf("%s: hosts[%d]: the same host twice", file, i)
		}
		seen[strings.ToLower(host)] = true
	}
	return h, nil
}

// Address is where a repository is: https://<host>/<path> or ssh://[<user>@]<host>/<path>. It never holds a password.
// Same compares what names the repository, not how it is written. The zero value is an address that is not known.
type Address struct{ scheme, user, host, path string } // the host with its port, the path as written with no / in front

// hostOrUser is a host with no port, or a user: nothing that ssh reads as an option, or a shell as a command.
var hostOrUser = regexp.MustCompile(`^[A-Za-z0-9._][A-Za-z0-9._-]*$`)

// ParseAddress reads an address of hierarchy.yaml. No message repeats the address, which may hold a password.
func ParseAddress(s string) (Address, error) {
	scheme, rest, ok := strings.Cut(s, "://")
	if !ok || scheme != "https" && scheme != "ssh" {
		return Address{}, errors.New("not an address: write https://<host>/<path> or ssh://[<user>@]<host>/<path>")
	}
	authority, path, _ := strings.Cut(rest, "/")
	user, host := "", authority
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		user, host = authority[:i], authority[i+1:]
		switch {
		case strings.Contains(user, ":"):
			return Address{}, errors.New("the address holds a credential")
		case scheme == "https":
			return Address{}, errors.New("an https address has no user name")
		case !hostOrUser.MatchString(user):
			return Address{}, errors.New("the user name of the address holds only letters, digits, . - and _, and starts with no -")
		}
	}
	return newAddress(scheme, user, host, path)
}

// ParseRemote reads an address of .gitmodules or of a remote. That is one of hierarchy.yaml, git@<host>:<path>, or in
// .gitmodules a relative one (./ or ../), which is resolved against base, the address of the repository that holds it.
func ParseRemote(s string, base Address) (Address, error) {
	if strings.HasPrefix(s, "./") || strings.HasPrefix(s, "../") {
		if base == (Address{}) {
			return Address{}, errors.New("a relative address, and the address of the repository that holds it is not known")
		}
		segments := strings.Split(strings.TrimSuffix(base.path, "/"), "/")
		for {
			if rest, ok := strings.CutPrefix(s, "./"); ok {
				s = rest
			} else if rest, ok := strings.CutPrefix(s, "../"); !ok {
				break
			} else if s = rest; len(segments) == 0 {
				return Address{}, errors.New("a relative address that leads above the host")
			} else {
				segments = segments[:len(segments)-1]
			}
		}
		if s == "" {
			return Address{}, errors.New("a relative address that names no repository")
		}
		return newAddress(base.scheme, base.user, base.host, strings.Join(append(segments, s), "/"))
	}
	if rest, ok := strings.CutPrefix(s, "git@"); ok {
		if host, path, ok := strings.Cut(rest, ":"); ok {
			return newAddress("ssh", "git", host, strings.TrimPrefix(path, "/"))
		}
	}
	return ParseAddress(s)
}

func newAddress(scheme, user, host, path string) (Address, error) {
	if err := checkHost(host); err != nil {
		return Address{}, err
	}
	if !utf8.ValidString(path) || strings.ContainsFunc(path, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return Address{}, errors.New("the address holds white space or a control character")
	}
	if strings.ContainsAny(path, "?#") {
		return Address{}, errors.New("the address holds a query or a fragment")
	}
	a := Address{scheme: scheme, user: user, host: host, path: path}
	if a.repository() == "" {
		return Address{}, errors.New("the address has no path")
	}
	for _, segment := range strings.Split(a.repository(), "/") {
		plain, err := url.PathUnescape(segment) // a server reads %2e%2e as ..
		if err != nil {
			return Address{}, errors.New("the path of the address holds a % that starts no character")
		}
		if plain == "" || plain == "." || plain == ".." {
			return Address{}, errors.New("the path of the address holds an empty segment, . or ..")
		}
	}
	return a, nil
}

// checkHost checks a host name with a port or without.
func checkHost(host string) error {
	name, port, hasPort := strings.Cut(host, ":")
	if !hostOrUser.MatchString(name) {
		return errors.New("a host name holds only letters, digits, . - and _, and starts with no -")
	}
	if !hasPort {
		return nil
	}
	if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 || port[0] == '0' {
		return errors.New("the port of a host is a number from 1 to 65535")
	}
	return nil
}

// repository is the path that names the repository: with no / and no .git at the end.
func (a Address) repository() string {
	return strings.TrimSuffix(strings.TrimSuffix(a.path, "/"), ".git")
}

// Same reports whether two addresses name one repository: host and path agree. The scheme, the user, and a .git or a /
// at the end do not count, nor does the case of the host, and on github.com that of the path. An address that is not
// known is the same as none.
func (a Address) Same(b Address) bool {
	if a.host == "" || lower(a.host) != lower(b.host) {
		return false
	}
	if lower(a.host) == "github.com" {
		return lower(a.repository()) == lower(b.repository())
	}
	return a.repository() == b.repository()
}

// lower lowers A to Z alone: strings.ToLower and EqualFold also take other letters for these, such as the Kelvin sign.
func lower(s string) string {
	return strings.Map(func(r rune) rune {
		if 'A' <= r && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// Name is the last segment of the path, as the messages use it, such as odin.
func (a Address) Name() string {
	r := a.repository()
	return r[strings.LastIndex(r, "/")+1:]
}

// String is the address as git takes it, and "" when it is not known. A git@<host>:<path> is written as ssh://.
func (a Address) String() string {
	switch {
	case a.host == "":
		return ""
	case a.user != "":
		return a.scheme + "://" + a.user + "@" + a.host + "/" + a.path
	}
	return a.scheme + "://" + a.host + "/" + a.path
}
