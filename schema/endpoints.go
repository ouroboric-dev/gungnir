package schema

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// The endpoints that ygg knows. Every other one is the operator's own.
const (
	EndpointClaude     = "claude"
	EndpointOpenRouter = "openrouter"
)

// The protocols that an endpoint may speak.
const (
	APIOpenAI    = "openai"    // chat completions
	APIAnthropic = "anthropic" // messages
)

// Endpoint is an entry of endpoints in factory.yaml: a place that serves models. ParseFactory fills in what the entry
// leaves out, so a reader needs no default of its own.
type Endpoint struct {
	// URL is the address, up to the part that the protocol adds. It has one form: lower case letters in the host, no
	// port that the scheme implies, and no slash at the end.
	URL        string            `yaml:"url"`
	API        string            `yaml:"api"`        // APIOpenAI or APIAnthropic
	Credential *CredentialSource `yaml:"credential"` // nil: none is named; claude and openrouter then read their usual variable
	Paid       bool              `yaml:"paid"`       // its sessions cost money by use, so they count towards the dollar caps
	Private    bool              `yaml:"private"`    // the operator states that nothing sent there is kept or used by others
	Inactivity string            `yaml:"inactivity"` // as Role.Inactivity, and in its place; "" means the role's
	// Models are the models it serves, by their common name. claude has none here: it serves what its gateway lists.
	Models map[string]EndpointModel `yaml:"models"`
}

// EndpointModel holds the facts of a model at one endpoint; they differ from place to place.
type EndpointModel struct {
	As      string   `yaml:"as"`      // the endpoint's own name for the model; the common name when the entry gives none
	Context int      `yaml:"context"` // tokens
	Output  int      `yaml:"output"`  // the longest answer, in tokens
	Images  bool     `yaml:"images"`  // it reads pictures there
	Efforts []string `yaml:"efforts"` // the words of effort that it takes there; none means that no effort is sent
	Price   *Price   `yaml:"price"`   // never nil at a paid endpoint; a price for cached tokens that is left out is the input price
}

// knownEndpoints is all that ygg knows of its two endpoints. No config changes a line of it. claude is not paid: its
// credential is a subscription's.
var knownEndpoints = map[string]Endpoint{
	EndpointClaude:     {URL: "https://api.anthropic.com", API: APIAnthropic},
	EndpointOpenRouter: {URL: "https://openrouter.ai/api/v1", API: APIOpenAI, Paid: true},
}

// KnownEndpoint returns what ygg knows of the endpoint called name, and false for one of the operator's own.
func KnownEndpoint(name string) (Endpoint, bool) {
	e, ok := knownEndpoints[name]
	return e, ok
}

// OnThisMachine reports whether the endpoint is a server on this machine. Two names say so, localhost and 127.0.0.1:
// another one that leads here is no such endpoint, and is refused when it is looked up.
func (e Endpoint) OnThisMachine() bool {
	u, err := url.Parse(e.URL)
	return err == nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
}

var (
	// endpointName has no comma, slash or dot: ygg run --serve takes names with commas between, or a file.
	endpointName = regexp.MustCompile(`^[a-z]([a-z0-9-]{0,30}[a-z0-9])?$`)
	plainKey     = regexp.MustCompile(`^[a-z_]{1,20}$`) // the form of every key of an endpoint, and of most slips in one
	envName      = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
)

// noEnvName is the refusal of a text that is no envName.
const noEnvName = "is not the name of an environment variable (letters, digits and _, not starting with a digit); it is not shown, since it may be the credential"

// longName is the length from which a wrong name of an endpoint is not shown, since it may be a pasted credential.
const longName = 21

// checkEndpointKeys refuses a bad key under endpoints before the schema does, which would report it at another place
// or with too much: a key inside a credential may be the credential, so it is never named.
func checkEndpointKeys(doc any) error {
	endpoints := child(doc, "endpoints")
	for _, name := range sortedKeys(endpoints) {
		if !endpointName.MatchString(name) {
			if strings.Contains(name, "@") {
				return errors.New("endpoints: holds a key with an @, which is not an endpoint's name; it is not shown, since it may hold a password")
			}
			const form = "is not an endpoint's name (lower case letters, digits and dashes, starting with a letter and not ending with a dash, 32 characters at most)"
			if len(name) >= longName {
				return errors.New("endpoints: holds a key that " + form + "; it is not shown, since a text that long may be a credential")
			}
			return fmt.Errorf("endpoints: %q %s", name, form)
		}
		entry := child(endpoints, name)
		if _, known := knownEndpoints[name]; known {
			for _, key := range []string{"url", "api", "paid", "private"} {
				if _, ok := entry[key]; ok {
					return fmt.Errorf("endpoints.%s.%s: ygg knows %s, so a config cannot set this", name, key, name)
				}
			}
		}
		if _, ok := entry["models"]; ok && name == EndpointClaude {
			return errors.New("endpoints.claude.models: claude serves the names that its gateway lists, so a config gives it no models")
		}
		for _, model := range sortedKeys(child(entry, "models")) {
			if !localName.MatchString(model) {
				if strings.Contains(model, "@") {
					return fmt.Errorf("endpoints.%s.models: holds a key with an @, which is not a model's common name; it is not shown, since it may hold a password", name)
				}
				return fmt.Errorf("endpoints.%s.models: %q is not a model's common name (1 to 64 characters from a-z, 0-9, '.', '_' and '-', starting with a letter or digit); the endpoint's own name goes in as", name, model)
			}
		}
		for key := range entry {
			if !plainKey.MatchString(key) {
				return fmt.Errorf("endpoints.%s: holds a key that an endpoint does not have; it is not shown, since it may be the credential", name)
			}
		}
		for key := range child(entry, "credential") {
			if key != "command" && key != "env" {
				return fmt.Errorf("endpoints.%s.credential: holds a key that is neither command nor env; it is not shown, since it may be the credential", name)
			}
		}
	}
	return nil
}

// child returns the mapping at key of doc, or nil when there is none.
func child(doc any, key string) map[string]any {
	m, _ := doc.(map[string]any)
	c, _ := m[key].(map[string]any)
	return c
}

// completeEndpoints holds each endpoint to what the schema cannot say, and fills in what it leaves out. doc is the
// document that f was decoded from: it says what was left out.
func (f *Factory) completeEndpoints(doc any) error {
	entries := child(doc, "endpoints")
	for _, name := range sortedKeys(f.Endpoints) {
		e, err := f.Endpoints[name].complete(name, child(entries, name))
		if err != nil {
			return fmt.Errorf("endpoints.%s.%w", name, err)
		}
		f.Endpoints[name] = e
	}
	return nil
}

// complete is completeEndpoints for one endpoint. Its errors start with the key inside the entry.
func (e Endpoint) complete(name string, entry map[string]any) (Endpoint, error) {
	if known, ok := knownEndpoints[name]; ok {
		e.URL, e.API, e.Paid = known.URL, known.API, known.Paid
	} else {
		var err error
		if e.URL, err = ownAddress(e.URL); err != nil {
			return e, fmt.Errorf("url: %w", err)
		}
		if e.API == APIAnthropic {
			return e, errors.New("api: anthropic is for claude alone; an endpoint of your own speaks openai")
		}
		e.API = APIOpenAI
		if _, ok := entry["paid"]; !ok {
			e.Paid = true // an endpoint that nobody described counts towards the caps
		}
	}
	if c := e.Credential; c != nil {
		switch {
		case len(c.Command) == 0 && !envName.MatchString(c.Env):
			return e, errors.New("credential.env: " + noEnvName)
		case !strings.HasPrefix(e.URL, "https://") && !e.OnThisMachine():
			return e, errors.New("credential: goes only over https, or to a server on this machine (localhost or 127.0.0.1)")
		}
	}
	for _, model := range sortedKeys(e.Models) {
		m, err := e.Models[model].complete(model, e.Paid, child(child(entry, "models"), model))
		if err != nil {
			return e, fmt.Errorf("models.%s.%w", model, err)
		}
		e.Models[model] = m
	}
	if checkInactivity("", e.Inactivity) != nil { // whose text holds the value
		return e, errors.New("inactivity: must be a duration between 30s and 1h; the value is not shown, since it may be the credential")
	}
	return e, nil
}

// complete is completeEndpoints for one model of an endpoint. Its errors start with the key inside the entry.
func (m EndpointModel) complete(name string, paid bool, entry map[string]any) (EndpointModel, error) {
	if m.As == "" {
		m.As = name // the schema refuses an empty one
	}
	if strings.TrimSpace(m.As) != m.As || strings.ContainsFunc(m.As, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return m, errors.New("as: must be one line of plain text with no space at either end")
	}
	// The ledger holds this name to the same definition, so a run that starts does not fail on its ledger for it.
	if validate("as", "run-record.schema.json#/$defs/no_address", m.As) != nil {
		return m, errors.New("as: is the address of a server; it must be the endpoint's own name for the model")
	}
	if m.Price == nil {
		if paid {
			return m, errors.New("price: is needed, since the endpoint is paid: {input: <dollars>, output: <dollars>} for a million tokens")
		}
		return m, nil
	}
	price := child(entry, "price")
	if _, ok := price["cache_read"]; !ok {
		m.Price.CacheRead = m.Price.Input
	}
	if _, ok := price["cache_write"]; !ok {
		m.Price.CacheWrite = m.Price.Input
	}
	return m, m.Price.check(paid)
}

var (
	urlHost = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?(\.[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?)*$`)
	// numberAtEnd finds a name that some resolvers read as an IPv4 address, such as 127.1 or 0x7f000001.
	numberAtEnd = regexp.MustCompile(`(^|\.)([0-9]+|0x[0-9a-f]*)$`)
	urlPath     = regexp.MustCompile(`^(/[A-Za-z0-9._~-]+)*/?$`)
)

// ownAddress returns the one form of the url of an endpoint of the operator's own. It takes only what every reader of
// an address reads in the same way, so that the address that is judged here is the one that is reached. No error holds
// a part of the url, which may have a password or a key in it.
func ownAddress(raw string) (string, error) {
	switch {
	case raw == "":
		return "", errors.New("is needed on an endpoint of your own, such as https://models.example/v1")
	case strings.Contains(raw, "@"):
		return "", errors.New("must hold no user and no @")
	case strings.ContainsAny(raw, "?#"):
		return "", errors.New("must hold no query and no fragment")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errors.New("is not an address that every program reads in the same way") // err holds the url
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", errors.New("must start with https:// or http://")
	}
	host := strings.ToLower(u.Hostname())
	if strings.HasPrefix(u.Host, "[") {
		ip, err := netip.ParseAddr(host)
		if err != nil || ip.Zone() != "" {
			return "", errors.New("the host in brackets must be an IPv6 address with no zone")
		}
		host = "[" + ip.String() + "]"
	} else if _, err := netip.ParseAddr(host); err != nil && (len(host) > 253 || !urlHost.MatchString(host) || numberAtEnd.MatchString(host)) {
		return "", errors.New("the host must be a name of ASCII letters, digits, dashes and dots with no dot at its end, or an IP address in full")
	}
	for _, name := range sortedKeys(knownEndpoints) {
		if known, err := url.Parse(knownEndpoints[name].URL); err != nil || host == known.Hostname() {
			return "", fmt.Errorf("is the address of %s, which ygg knows: use the endpoint %s", name, name)
		}
	}
	port := ""
	if strings.HasSuffix(u.Host, ":") {
		return "", errors.New("has a colon and no port after it")
	}
	if p := u.Port(); p != "" {
		n, err := strconv.ParseUint(p, 10, 16)
		if err != nil || n == 0 {
			return "", errors.New("the port must be from 1 to 65535")
		}
		if implied := map[string]uint64{"https": 443, "http": 80}[u.Scheme]; n != implied {
			port = ":" + strconv.FormatUint(n, 10)
		}
	}
	path := u.EscapedPath()
	if segments := strings.Split(path, "/"); !urlPath.MatchString(path) || slices.Contains(segments, ".") || slices.Contains(segments, "..") {
		return "", errors.New("the path may hold letters, digits and . _ ~ - between single slashes, and no . or .. alone")
	}
	return u.Scheme + "://" + host + port + strings.TrimSuffix(path, "/"), nil
}

// Effort returns the word of effort that a role's sessions send to the model: the role's own (Role.Reasoning), or, for
// a role that sets none, the highest that the model lists, and "off" when it lists nothing else. "" means that none is
// sent: the model lists none, whatever the role asks for. A word that is not listed is refused.
func (m EndpointModel) Effort(role string) (string, error) {
	if len(m.Efforts) == 0 {
		return "", nil
	}
	if role != "" {
		if !slices.Contains(m.Efforts, role) {
			return "", fmt.Errorf("the reasoning effort %q is not one that the model takes there: %s", role, strings.Join(m.Efforts, ", "))
		}
		return role, nil
	}
	for _, e := range []string{"high", "medium", "low"} {
		if slices.Contains(m.Efforts, e) {
			return e, nil
		}
	}
	return "off", nil
}
