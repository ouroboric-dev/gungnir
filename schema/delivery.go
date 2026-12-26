package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// DeliveryFile is the name of the delivery record in the records of a run in a copy.
const DeliveryFile = "delivery.json"

// Delivery is a run's delivery.json, version 1: the branch that the run delivers in each repository, and how far that
// got (change run-copy-and-single-repository, R1). Odin writes it as a whole, after each repository.
type Delivery struct {
	Version      int             `json:"version"` // 1
	Run          string          `json:"run"`
	Repositories []DeliveredRepo `json:"repositories"` // one for each path; may be empty, never nil
}

// DeliveredRepo is one repository of a delivery.
type DeliveredRepo struct {
	Path     string `json:"path"`                // from the project; "." is the project, and no leaf
	Kind     string `json:"kind"`                // umbrella, leaf or single
	State    string `json:"state"`               // pending, delivered or kept
	Reason   string `json:"reason,omitempty"`    // why it is kept (required then), why the last try of a pending one failed, or what the person has to know of a delivered one
	Created  bool   `json:"created,omitempty"`   // the run made the repository
	Branch   string `json:"branch"`              // ygg/<run>, in the operator's repository
	Base     string `json:"base"`                // the commit it started from; of a created one, its first commit
	Landed   string `json:"landed"`              // the commit to deliver
	Previous string `json:"previous,omitempty"`  // where an earlier delivery of this run left the branch
	GitDir   string `json:"git_dir"`             // where the branch is, or for a kept one where the commit is; absolute
	Address  string `json:"address,omitempty"`   // where a push goes, as checkAddress accepts it
	Pushed   string `json:"pushed,omitempty"`    // the commit that was pushed, or whose change was
	PushedAt string `json:"pushed_at,omitempty"` // when, RFC 3339; set together with Pushed
}

// ParseDelivery parses a delivery.json. The schema holds each field to its form; the rest is checked here: one entry
// for each path, the branch of the run, a git folder with no control character, a real time, and an address that
// checkAddress accepts.
func ParseDelivery(file string, data []byte) (*Delivery, error) {
	var d Delivery
	if err := parseJSON(file, "delivery.schema.json", data, &d); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for i, r := range d.Repositories {
		at := fmt.Sprintf("%s: repositories[%d]", file, i)
		if seen[r.Path] {
			return nil, fmt.Errorf("%s.path: a second entry for %s", at, r.Path)
		}
		seen[r.Path] = true
		if want := "ygg/" + d.Run; r.Branch != want {
			return nil, fmt.Errorf("%s.branch: %q is not %s, the branch of this run", at, r.Branch, want)
		}
		if strings.ContainsFunc(r.GitDir, unicode.IsControl) {
			return nil, fmt.Errorf("%s.git_dir: %q holds a control character", at, r.GitDir)
		}
		if r.PushedAt != "" {
			if _, err := time.Parse(time.RFC3339, r.PushedAt); err != nil {
				return nil, fmt.Errorf("%s.pushed_at: %q is not an RFC 3339 time", at, r.PushedAt)
			}
		}
		if err := checkAddress(r.Address); err != nil {
			return nil, fmt.Errorf("%s.address: %w", at, err)
		}
	}
	return &d, nil
}

var (
	// webScheme finds http: or https: in an address that has no ://.
	webScheme = regexp.MustCompile(`(?i)(^|[^a-z0-9])https?:`)
	// remoteHelper is how an address names a remote helper, a program that git runs (ext::).
	remoteHelper = regexp.MustCompile(`^[A-Za-z0-9+.-]*::`)
	// schemes are the schemes that an address may have, and whether a user part may stand in it. For any other one,
	// foo:// or HTTPS://, git runs a remote helper of that name.
	schemes = map[string]bool{
		"https": false, "http": false, "git": false, "file": false,
		"ssh": true, "git+ssh": true, "ssh+git": true,
	}
)

// checkAddress refuses an address that starts with -, that names a remote helper (ext::), whose scheme is not one of
// schemes, or that holds a control character. In a URL, and in the scp form (git@host:path), it refuses a user or a
// host that starts with -. In a URL it refuses a password, and any user part unless it goes over ssh, since a token may
// stand there as the user name. It does not judge the path, the query or the fragment of a URL: a token written there
// is not found, and neither is one in the scp form. No message repeats the address.
func checkAddress(address string) error {
	switch {
	case strings.HasPrefix(address, "-"):
		return errors.New("it starts with -, so git would read it as an option")
	case remoteHelper.MatchString(address):
		return errors.New("it uses a git remote helper (::)")
	case strings.ContainsFunc(address, unicode.IsControl):
		return errors.New("it holds a control character")
	}
	optionHost := errors.New("its user or host starts with -, so ssh would read it as an option")
	unreadable := errors.New("it cannot be read as a URL")
	scheme, rest, isURL := strings.Cut(address, "://")
	if !isURL {
		if webScheme.MatchString(address) && strings.Contains(address, "@") { // https:/TOKEN@host
			return unreadable
		}
		host, _, scp := strings.Cut(address, ":")
		if !scp || strings.Contains(host, "/") {
			return nil // a folder
		}
		// The bracket may stand before the user ([git@host:22]:path) or before the host (git@[::1]:path).
		user, host := "", host
		if i := strings.LastIndex(host, "@"); i >= 0 {
			user, host = host[:i], host[i+1:]
		}
		if strings.HasPrefix(strings.TrimPrefix(user, "["), "-") || strings.HasPrefix(strings.TrimPrefix(host, "["), "-") {
			return optionHost
		}
		return nil
	}
	userAllowed, known := schemes[scheme]
	if !known {
		return errors.New("its scheme is none of https, http, ssh, git+ssh, ssh+git, file and git")
	}
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}
	if authority == "" && strings.HasPrefix(scheme, "http") && strings.Contains(rest, "@") { // https:///TOKEN@host
		return unreadable
	}
	u, err := url.Parse(scheme + "://" + authority)
	if err != nil {
		return unreadable
	}
	user := u.User.Username()
	if strings.HasPrefix(user, "-") || strings.HasPrefix(u.Hostname(), "-") {
		return optionHost
	}
	if u.User == nil {
		return nil
	}
	if !userAllowed {
		return errors.New("it has a user part, which may be a token; only an ssh address has one")
	}
	if _, set := u.User.Password(); set || strings.Contains(user, ":") { // a colon written as %3A
		return errors.New("its user part holds a password")
	}
	if strings.ContainsFunc(user, unicode.IsControl) { // written as %0A
		return errors.New("it holds a control character")
	}
	return nil
}

// Encode returns the bytes of a delivery.json. It refuses a delivery that ParseDelivery would refuse, or would read as
// another one.
func (d *Delivery) Encode() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(d); err != nil {
		return nil, fmt.Errorf("%s: %w", DeliveryFile, err)
	}
	back, err := ParseDelivery(DeliveryFile, b.Bytes())
	if err != nil {
		return nil, fmt.Errorf("refusing to write a delivery that doesn't parse: %w", err)
	}
	if !reflect.DeepEqual(d, back) { // such as a folder whose name is not UTF-8
		return nil, fmt.Errorf("%s: refusing to write a delivery that JSON cannot hold as it is", DeliveryFile)
	}
	return b.Bytes(), nil
}
