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
	Reason   string `json:"reason,omitempty"`    // why it is kept (required then), or why the last try of a pending one failed
	Created  bool   `json:"created,omitempty"`   // the run made the repository
	Branch   string `json:"branch"`              // the branch in the operator's repository
	Base     string `json:"base"`                // the commit it started from; of a created one, its first commit
	Landed   string `json:"landed"`              // the commit to deliver
	Previous string `json:"previous,omitempty"`  // where an earlier delivery of this run left the branch
	GitDir   string `json:"git_dir"`             // where the branch is, or for a kept one where the commit is; absolute
	Address  string `json:"address,omitempty"`   // where a push goes; never with a password, and a user name only over ssh
	Pushed   string `json:"pushed,omitempty"`    // the commit that was pushed, or whose change was
	PushedAt string `json:"pushed_at,omitempty"` // when, RFC 3339; set together with Pushed
}

// ParseDelivery parses a delivery.json. The schema holds each field to its form; the rest is checked here: one entry
// for each path, a real time, and an address with no password or token, which no message repeats.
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
		if r.PushedAt != "" {
			if _, err := time.Parse(time.RFC3339, r.PushedAt); err != nil {
				return nil, fmt.Errorf("%s.pushed_at: %q is not an RFC 3339 time", at, r.PushedAt)
			}
		}
		if err := checkNoSecret(r.Address); err != nil {
			return nil, fmt.Errorf("%s.address: %w", at, err)
		}
	}
	return &d, nil
}

// webScheme finds http: or https: in an address, also after a remote helper (ext::https:) or a prefix (git+https:).
var webScheme = regexp.MustCompile(`(?i)(^|[^a-z0-9])https?:`)

// checkNoSecret refuses an address that holds a password, and one that has any user part unless it goes over ssh: a
// token may stand there as the user name. It also refuses a URL that cannot be read, since it may hold either. Its
// messages never repeat the address. In git@host:path and in a folder there is no place for a password.
func checkNoSecret(address string) error {
	unreadable := errors.New("it cannot be read as a URL")
	scheme, rest, isURL := strings.Cut(address, "://")
	if !isURL {
		if webScheme.MatchString(address) && strings.Contains(address, "@") { // https:/TOKEN@host
			return unreadable
		}
		return nil
	}
	u, err := url.Parse("x://" + rest) // the scheme may be one that url.Parse refuses, such as ext::https
	if err != nil {
		return unreadable
	}
	if u.Host == "" && webScheme.MatchString(scheme+":") && strings.Contains(rest, "@") { // https:///TOKEN@host
		return unreadable
	}
	if u.User == nil {
		return nil
	}
	switch strings.ToLower(scheme) {
	case "ssh", "git+ssh", "ssh+git":
	default:
		return errors.New("it has a user part, which may be a token; only an ssh address has one")
	}
	if _, set := u.User.Password(); set || strings.Contains(u.User.Username(), ":") { // a colon written as %3A
		return errors.New("it holds a password; an address in a delivery holds none")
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
