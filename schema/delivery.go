package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"reflect"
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
	Address  string `json:"address,omitempty"`   // where a push goes; never with a password
	Pushed   string `json:"pushed,omitempty"`    // the commit that was pushed, or whose change was
	PushedAt string `json:"pushed_at,omitempty"` // when, RFC 3339; set together with Pushed
}

// ParseDelivery parses a delivery.json. The schema holds each field to its form; the rest is checked here: one entry
// for each path, a real time, and an address with no password, which no message repeats.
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
		if err := checkNoPassword(r.Address); err != nil {
			return nil, fmt.Errorf("%s.address: %w", at, err)
		}
	}
	return &d, nil
}

// checkNoPassword refuses a URL that holds a password, and one that cannot be read, since it may hold one. Its
// messages never repeat the address. An address with no scheme (git@host:path, a folder) has no place for a password.
func checkNoPassword(address string) error {
	i := strings.Index(address, "://")
	if i < 0 {
		return nil
	}
	// What is before :// may be a remote helper and a scheme (ext::https), so only what follows is read.
	u, err := url.Parse("x" + address[i:])
	if err != nil {
		return errors.New("it cannot be read as a URL")
	}
	if _, set := u.User.Password(); set {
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
