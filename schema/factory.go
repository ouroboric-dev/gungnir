package schema

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"

	"github.com/ouroboric-dev/gungnir"
)

// Factory is factory.yaml.
type Factory struct {
	Mode    gungnir.Mode            `yaml:"mode"`
	Gates   map[gungnir.Gate]string `yaml:"gates"`
	Roles   map[string]Role         `yaml:"roles"`
	Budget  Budget                  `yaml:"budget"`
	Privacy string                  `yaml:"privacy"`
	Sandbox *Sandbox                `yaml:"sandbox"` // required when a role runs a real agent (spec §6)
	Skills  Skills                  `yaml:"skills"`
	Realms  *Realms                 `yaml:"realms"` // where the realm leaves are, so a leaf's pinned realm can be found
	Graphs  *Graphs                 `yaml:"graphs"` // where the graph packs are, so --graph can name one
	Models  *Models                 `yaml:"models"` // gone from the format, so it is never set
	Grader  *Grader                 `yaml:"grader"` // where the benchmark tasks and the hidden suites are, and the limits of a grading run (spec §11)
	// Libraries names the process libraries (git folders) by library name; the name MUST equal the library.yaml's.
	Libraries map[string]LibraryDir `yaml:"libraries"`
	// Params gives parameter values by graph ref, such as voluspa/software. The resolver checks each value
	// against the parameters the graph declares.
	Params       map[string]map[string]any `yaml:"params"`
	DefaultGraph string                    `yaml:"default_graph"` // a graph ref; the run's graph when --graph is not given (slice 2)
	// Workspace names the workspace of the run dashboard: lower case words joined by dashes, 32 characters at most.
	Workspace string `yaml:"workspace,omitempty"`
	// RunName says how a run's name is made; optional.
	RunName *RunName `yaml:"run_name,omitempty"`
	// Trackers ties each project to its tracker program; optional.
	Trackers []FactoryTracker `yaml:"trackers"`
	// Endpoints says where models are served, by the endpoint's name; optional. ParseFactory fills in what each entry
	// leaves out, and what ygg knows of claude and openrouter.
	Endpoints map[string]Endpoint `yaml:"endpoints"`
	// Credentials is gone from the format, so it is never set: a credential stands at its endpoint.
	Credentials map[string]CredentialSource `yaml:"credentials"`
	// Wait is how long a process stays at an approval point for its answer: nil means the factory's own time, and 0
	// means that no process stays (change a-run-that-waits).
	Wait *Duration `yaml:"wait,omitempty"`
	// Serve is the operator's standing choice of who serves the steps; nil when there is none. A run file takes its
	// place whole.
	Serve *Serve `yaml:"serve"`
	// Replace gives a role of a graph another agent, model and effort than the graph chose: by the graph that is run,
	// <library>/<graph> or a graph pack's name, then by the role.
	Replace map[string]map[string]Choice `yaml:"replace"`
}

// CredentialSource says where a credential comes from: a program and its arguments, run with no shell, or, at an
// endpoint alone, a variable of the environment.
type CredentialSource struct {
	Command []string `yaml:"command"`
	Env     string   `yaml:"env"` // the variable's name, never the credential
}

// The names of the credentials that Factory.Credentials may hold.
const (
	CredentialClaude     = "claude"
	CredentialOpenRouter = "openrouter"
)

// NamesCredentialCommand says whether the config names a command for any credential or tracker token.
func (f *Factory) NamesCredentialCommand() bool {
	for _, e := range f.Endpoints {
		if e.Credential != nil && len(e.Credential.Command) > 0 {
			return true
		}
	}
	return len(f.Credentials) > 0 || slices.ContainsFunc(f.Trackers, func(t FactoryTracker) bool { return t.Token != nil })
}

// FactoryTracker says which tracker program serves a project, and where and with which credential it works.
type FactoryTracker struct {
	Project string `yaml:"project"` // the project's name, compared as exact text
	Kind    string `yaml:"kind"`    // command: the tracker is a program the factory runs
	Command string `yaml:"command"` // the program
	Scope   string `yaml:"scope"`   // the operator's scope in the tracker, such as acme/shop; optional
	URL     string `yaml:"url"`     // the tracker's URL; optional, and not checked here
	// TokenEnv names the environment variable that holds the credential. It never holds the credential, and the loader never reads the variable.
	TokenEnv string `yaml:"token_env"`
	// Token names the command that gives the credential, in place of TokenEnv; an entry never has both.
	Token *CredentialSource `yaml:"token"`
	// Settings is for the adapter, as text; optional and never a credential. Of its names ygg reads
	// gungnir.TrackerSettingRun alone.
	Settings map[string]string `yaml:"settings"`
}

var (
	settingName = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	// settingText is one line with no control character, and more than spaces; factory.schema.json says the same.
	settingText = regexp.MustCompile(`^[^\x00-\x1f\x7f-\x{9f}\x{2028}\x{2029}]*[^\x00-\x1f\x7f-\x{9f}\x{2028}\x{2029}\p{Zs}][^\x00-\x1f\x7f-\x{9f}\x{2028}\x{2029}]*$`)
)

// checkSettings refuses a bad name or text of a tracker entry's settings before the schema does, to say where it is:
// the schema library reports a bad name at a place that has nothing to do with it. A value that is no text is left to
// the schema. The message never holds a value.
func checkSettings(file string, doc any) error {
	m, _ := doc.(map[string]any)
	entries, _ := m["trackers"].([]any)
	for i, e := range entries {
		entry, _ := e.(map[string]any)
		settings, _ := entry["settings"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(settings)) {
			if !settingName.MatchString(name) {
				return fmt.Errorf("%s: trackers[%d].settings: %q is not a setting name (a lower case letter, then lower case letters, digits and _)", file, i, name)
			}
			if v, ok := settings[name].(string); ok && !settingText.MatchString(v) {
				return fmt.Errorf("%s: trackers[%d].settings.%s: want one line of text, not only spaces, with no control character", file, i, name)
			}
		}
	}
	return nil
}

// checkTrackerSecrets refuses a tracker entry whose fault may be a pasted credential, before the schema does, which would
// print it: a token_env that is no variable's name, and a key that is none of ours in the entry or in its token.
func checkTrackerSecrets(doc any) error {
	root, _ := doc.(map[string]any)
	entries, _ := root["trackers"].([]any)
	for i, e := range entries {
		entry, _ := e.(map[string]any)
		if v, ok := entry["token_env"].(string); ok && !envName.MatchString(v) {
			return fmt.Errorf("trackers[%d].token_env: %s", i, noEnvName)
		}
		for key := range entry {
			if !plainKey.MatchString(key) {
				return fmt.Errorf("trackers[%d]: holds a key that a tracker does not have (it has project, kind, command, scope, url, token_env, token and settings); it is not shown, since it may be the credential", i)
			}
		}
		for key := range child(entry, "token") {
			if !plainKey.MatchString(key) {
				return fmt.Errorf("trackers[%d].token: holds a key that is not command; it is not shown, since it may be the credential", i)
			}
		}
	}
	return nil
}

// nameEndpointKeys adds to a schema refusal the dotted key of each fault under endpoints, such as
// endpoints.claude.credential, since the schema's own message names a JSON pointer.
func nameEndpointKeys(err error) error {
	var invalid *jsonschema.ValidationError
	if !errors.As(err, &invalid) {
		return err
	}
	var keys []string
	var walk func(*jsonschema.ValidationError)
	walk = func(v *jsonschema.ValidationError) {
		for _, c := range v.Causes {
			walk(c)
		}
		at := v.InstanceLocation
		if len(v.Causes) > 0 || len(at) == 0 || at[0] != "endpoints" {
			return
		}
		key := strings.Join(at, ".")
		var inside []string
		switch k := v.ErrorKind.(type) {
		case *kind.AdditionalProperties:
			inside = k.Properties
		case *kind.Required:
			inside = k.Missing
		default:
			keys = append(keys, key)
		}
		for _, p := range inside {
			keys = append(keys, key+"."+p)
		}
	}
	walk(invalid)
	if len(keys) == 0 {
		return err
	}
	slices.Sort(keys)
	return hidePasswords(fmt.Errorf("%w\nkey: %s", err, strings.Join(keys, ", ")))
}

// checkTrackers refuses two entries for the same project, compared as exact text, and an entry that names both
// token_env and token.
func (f *Factory) checkTrackers() error {
	seen := map[string]bool{}
	for _, t := range f.Trackers {
		if seen[t.Project] {
			return fmt.Errorf("trackers: project %q is listed twice", t.Project)
		}
		seen[t.Project] = true
		if t.TokenEnv != "" && t.Token != nil {
			return fmt.Errorf("trackers: project %q names both token_env and token", t.Project)
		}
	}
	return nil
}

// RunName says how a run's name is made.
type RunName struct {
	Reference RunReference `yaml:"reference"`
}

// RunReference says how the reference in a run's name is found.
type RunReference struct {
	Pattern string `yaml:"pattern"` // a Go regular expression with exactly one capture group
}

// check refuses a pattern that does not compile or does not have exactly one capture group.
func (r *RunName) check() error {
	re, err := regexp.Compile(r.Reference.Pattern)
	if err != nil {
		return fmt.Errorf("run_name.reference.pattern does not compile: %w", err)
	}
	if n := re.NumSubexp(); n != 1 {
		return fmt.Errorf("run_name.reference.pattern has %d capture groups, wants exactly one", n)
	}
	return nil
}

// LibraryDir says where a process library is and whether the graph editor may write to it.
type LibraryDir struct {
	Dir      string `yaml:"dir"`      // a clean, absolute folder, not the root
	Writable bool   `yaml:"writable"` // what the graph editor may write (slice 3)
}

// Models says where the operator's list of local models is (local-models spec §3.1).
type Models struct {
	File string `yaml:"file"` // an absolute path
}

// Grader says where grading finds its inputs and how much it may use (spec §11, change benchmark-split).
// Nothing is defaulted: the operator sets every limit.
type Grader struct {
	TasksDir string   `yaml:"tasks_dir"` // a checkout of the task repo (mimir): <dir>/<task id>/{task.toml,instruction.md,environment/}
	SuiteDir string   `yaml:"suite_dir"` // the store of hidden suites: <dir>/<task id>/<suite>/tests/. It is never mounted into an agent's sandbox
	Timeout  Duration `yaml:"timeout"`   // the most one grading run's container may run
	Memory   string   `yaml:"memory"`    // the container's memory limit, such as 4g; "none" is no limit (an engine that cannot apply one)
	CPUs     int      `yaml:"cpus"`      // the container's CPUs; 0 is no limit
}

// Realms says where the operator keeps the realm leaves: a folder with one checkout of each, such as
// the yggdrasil umbrella (<dir>/midgard-react/pack.yaml). A project pins the version it needs, and a
// run uses the checkout only if it is at that version (change realm-leaf-naming).
type Realms struct {
	Dir string `yaml:"dir"`
}

// Graphs says where the operator keeps the graph packs: a folder with one pack per graph, such as the
// voluspa leaf (<dir>/software/pack.yaml). A run finds its graph there by name (change voluspa).
type Graphs struct {
	Dir string `yaml:"dir"`
}

// Sandbox says where the container engine is and how it sees the host's files (spec §6; sandbox
// spike, decided 2026-10-14). The factory sets it here and never reads the shell's CONTAINER_HOST.
type Sandbox struct {
	Engine string  `yaml:"engine"` // the engine's socket, such as unix:///mnt/wsl/podman-sockets/.../podman-user.sock
	Mounts []Mount `yaml:"mounts"` // host path prefixes the engine sees under another path
}

// Mount says that the engine sees the host path Host as Engine, such as a bind mount into /mnt/wsl.
type Mount struct {
	Host   string `yaml:"host"`
	Engine string `yaml:"engine"`
}

// Skills configures skill loading (spec §5.1).
type Skills struct {
	PrivateDir string `yaml:"private_dir"` // an operator's private skills, which run.json records
}

// Role maps a role to an agent adapter and a model (spec §5). Agent and Model are both empty when the entry holds only
// limits: a graph then has to choose, and no adapter is looked up for "".
type Role struct {
	Agent      string `yaml:"agent"`
	Model      string `yaml:"model"`
	Price      *Price `yaml:"price"`      // gone from the format, so it is never set: EndpointModel.Price
	Reasoning  string `yaml:"reasoning"`  // optional: low, medium, high or off; "" means unset; EndpointModel.Effort says what is sent
	Inactivity string `yaml:"inactivity"` // optional: a Go duration from 30s to 1h; how long the adapter waits for output before it stops a session; "" means unset: opencode and pi apply 5m, claude-code no limit, and scripted ignores it
	Images     bool   `yaml:"images"`     // gone from the format, so it is never set: EndpointModel.Images
	// Options is the adapter's own block, such as the script of a scripted role. The loader reads none of it: the
	// adapter's spec holds it to a schema (Adapters.CheckOptions).
	Options map[string]any `yaml:"options"`
}

// Price is a model's price in dollars per million tokens.
type Price struct {
	Input      float64 `yaml:"input"`
	Output     float64 `yaml:"output"`
	CacheRead  float64 `yaml:"cache_read"`
	CacheWrite float64 `yaml:"cache_write"`
}

// check refuses a price that is not a finite number: NaN makes every cap comparison false, and infinity never trips one.
// Every price is not negative; with paid, input and output are also above 0, as a local model's price is.
func (p Price) check(paid bool) error {
	for _, c := range []struct {
		field string
		v     float64
		above bool
	}{{"input", p.Input, paid}, {"output", p.Output, paid}, {"cache_read", p.CacheRead, false}, {"cache_write", p.CacheWrite, false}} {
		switch {
		case math.IsNaN(c.v) || math.IsInf(c.v, 0):
			return fmt.Errorf("price.%s must be a finite number", c.field)
		case c.v < 0:
			return fmt.Errorf("price.%s must not be negative", c.field)
		case c.above && c.v == 0:
			return fmt.Errorf("price.%s is required and above 0", c.field)
		}
	}
	return nil
}

// Budget holds the caps. Both are required, and the factory ships no default values.
type Budget struct {
	PerRun  Cap    `yaml:"per_run"`
	PerDay  Cap    `yaml:"per_day"`
	Journal string `yaml:"journal"` // an absolute folder for the spend journal the per-day cap sums; "" means the operator's state folder
}

// Cap limits tokens and turns, and dollars when an endpoint that a run may use is paid.
type Cap struct {
	Tokens int64   `yaml:"tokens"`
	Turns  int64   `yaml:"turns"`
	USD    float64 `yaml:"usd"`
}

// Reached returns the first limit of c that u has reached, or nil. A limit is reached when use equals
// it, so a cap of zero stops everything. Dollars count only when usd is true, which is when an endpoint
// is paid (see PaysPerToken), and then only what was billed (Usage.BilledUSD): a subscription's dollar
// figure is what its sessions would cost on the API, and nobody charges it.
func (c Cap) Reached(scope gungnir.CapScope, u gungnir.Usage, usd bool) *gungnir.CapError {
	switch {
	case u.CapTokens() >= c.Tokens:
		return &gungnir.CapError{Scope: scope, Dimension: gungnir.CapTokens, Used: float64(u.CapTokens()), Limit: float64(c.Tokens)}
	case u.Turns >= c.Turns:
		return &gungnir.CapError{Scope: scope, Dimension: gungnir.CapTurns, Used: float64(u.Turns), Limit: float64(c.Turns)}
	case usd && u.BilledUSD >= c.USD:
		return &gungnir.CapError{Scope: scope, Dimension: gungnir.CapUSD, Used: u.BilledUSD, Limit: c.USD}
	}
	return nil
}

// PaysPerToken reports whether an endpoint that a run may use is paid, so the caps count dollars. One that serves no
// model is used by no run.
func (f *Factory) PaysPerToken() bool {
	for _, e := range f.Endpoints {
		if e.Paid && len(e.Models) > 0 {
			return true
		}
	}
	return false
}

// PaidModel reports whether a role on agent and model bills a paid API: false for a local model, and
// otherwise what the adapters say. An adapter they don't know is paid, so it needs a spend limit.
// It is for a caller that has only the agent and the model: Paid then sees a Role with only Agent and Model set.
func PaidModel(ad Adapters, agent, model string) bool {
	if _, local := LocalModel(model); local {
		return false
	}
	return ad.Paid(Role{Agent: agent, Model: model})
}

// localPrefix starts the reference of a model that a local server runs.
const localPrefix = "local/"

var localName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// LocalModel reports whether model is a local model reference, local/<name>, and returns its name.
func LocalModel(model string) (name string, ok bool) {
	name, found := strings.CutPrefix(model, localPrefix)
	if !found || !localName.MatchString(name) {
		return "", false
	}
	return name, true
}

// LocalModels returns the sorted, distinct names of the local models the roles of f use.
func (f *Factory) LocalModels() []string {
	var names []string
	for _, r := range f.Roles {
		if name, ok := LocalModel(r.Model); ok && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// CapsError lists the cap fields that factory.yaml lacks.
type CapsError struct {
	File    string
	Missing []string
	Paid    bool // an endpoint that a run may use is paid, so the caps need usd too
}

func (e *CapsError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s has no complete budget caps, so nothing runs. Missing:\n", e.File)
	for _, m := range e.Missing {
		fmt.Fprintf(&b, "  - %s\n", m)
	}
	usd := ""
	if e.Paid {
		usd = ", usd: <dollars>"
	}
	b.WriteString("Set your own limits in it; the factory ships no defaults:\n  budget:\n")
	fmt.Fprintf(&b, "    per_run: { tokens: <tokens>, turns: <turns>%s }\n", usd)
	fmt.Fprintf(&b, "    per_day: { tokens: <tokens>, turns: <turns>%s }\n", usd)
	return b.String()
}

// LoadFactory reads and parses a factory.yaml file.
func LoadFactory(path string, ad Adapters) (*Factory, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseFactory(path, data, ad)
}

// ParseFactory parses factory.yaml. A key that endpoints took the place of is refused with the new lines, before all
// else. Incomplete caps give a *CapsError before nearly every other check, so the operator learns what to set; the
// endpoints' names come first, since that error holds one. The gate overrides are checked against the file's own mode.
func ParseFactory(file string, data []byte, ad Adapters) (*Factory, error) {
	doc, err := decodeYAML(file, data)
	if err != nil {
		return nil, err
	}
	if err := checkOldForms(doc); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	return parseFactory(file, doc, data, ad, unmarshalKnown)
}

// parseFactory is ParseFactory once the old forms are gone from doc, the document in data. unmarshal reads data into the
// Factory: with unmarshalKnown, a key that doc lost would be refused.
func parseFactory(file string, doc any, data []byte, ad Adapters, unmarshal func([]byte, any) error) (*Factory, error) {
	if err := checkOldScript(file, doc); err != nil {
		return nil, err
	}
	if err := checkEndpointKeys(doc); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	if err := checkCaps(file, doc); err != nil {
		return nil, err
	}
	if err := checkSettings(file, doc); err != nil {
		return nil, err
	}
	if err := checkTrackerSecrets(doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := checkReplaceKeys(doc); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	if err := checkRoleEntries(doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := validate(file, "factory.schema.json", doc); err != nil {
		return nil, nameEndpointKeys(err)
	}
	if err := checkAgents(file, doc, ad); err != nil {
		return nil, err
	}
	var f Factory
	if err := unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := f.checkTrackers(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := f.completeEndpoints(doc); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := f.checkPlaces(ad); err != nil {
		return nil, hidePasswords(fmt.Errorf("%s: %w", file, err))
	}
	if f.Mode == "" {
		f.Mode = gungnir.ModeKeyPoints
	}
	if f.Privacy == "" {
		f.Privacy = "standard"
	}
	if err := f.CheckGates(f.Mode); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if err := f.checkInactivity(); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	if w := f.Workspace; w != "" && !ValidWorkspace(w) {
		return nil, fmt.Errorf("%s: workspace %q is not a workspace name (lower case letters, digits and dashes, starting with a letter, 32 characters at most, not %q or %q)", file, w, "a", "api")
	}
	if f.RunName != nil {
		if err := f.RunName.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
	}
	if err := f.checkSandbox(ad); err != nil {
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	for _, name := range sortedKeys(f.Roles) {
		if f.Roles[name].Agent == "" {
			continue // it has no options either
		}
		if err := ad.CheckOptions(f.Roles[name]); err != nil {
			return nil, fmt.Errorf("%s: role %s: %w", file, name, err)
		}
	}
	return &f, nil
}

// checkAgents refuses a role whose agent the adapters don't know, in the words the schema's enum used, so the
// text of the refusal is what it always was.
func checkAgents(file string, doc any, ad Adapters) error {
	root, _ := doc.(map[string]any)
	roles, _ := root["roles"].(map[string]any)
	var lines []string
	for _, name := range sortedKeys(roles) {
		role, _ := roles[name].(map[string]any)
		if agent, _ := role["agent"].(string); agent != "" && !ad.Known(agent) {
			ptr := strings.NewReplacer("~", "~0", "/", "~1").Replace(name)
			lines = append(lines, fmt.Sprintf("\n- at '/roles/%s/agent': value must be one of '%s'", ptr, strings.Join(ad.Names(), "', '")))
		}
	}
	if len(lines) == 0 {
		return nil
	}
	return fmt.Errorf("%s: jsonschema validation failed with 'https://github.com/ouroboric-dev/gungnir/schema/factory.schema.json#'%s", file, strings.Join(lines, ""))
}

// checkOldScript tells the operator of a config from before options: where script went. A role that has a
// top-level script and no options: is an old one; the hint is no compatibility layer, the config is still refused.
func checkOldScript(file string, doc any) error {
	root, _ := doc.(map[string]any)
	roles, _ := root["roles"].(map[string]any)
	for _, name := range sortedKeys(roles) {
		role, _ := roles[name].(map[string]any)
		if _, has := role["options"]; has {
			continue
		}
		if script, ok := role["script"]; ok {
			return fmt.Errorf("%s: role %s: script: is now options: { script: %v }", file, name, script)
		}
	}
	return nil
}

// paidEndpoint names the first endpoint of the document that is paid and serves a model, or "". It is PaysPerToken for a
// document that no check has seen yet.
func paidEndpoint(doc any) string {
	endpoints := child(doc, "endpoints")
	for _, name := range sortedKeys(endpoints) {
		paid := child(endpoints, name)["paid"] != false // an own endpoint is paid unless it says that it is not
		if known, ok := knownEndpoints[name]; ok {
			paid = known.Paid
		}
		if paid && len(child(child(endpoints, name), "models")) > 0 {
			return name
		}
	}
	return ""
}

func checkCaps(file string, doc any) error {
	root, _ := doc.(map[string]any)
	paid := paidEndpoint(doc)
	budget, _ := root["budget"].(map[string]any)
	var missing []string
	for _, c := range []string{"per_run", "per_day"} {
		cp, ok := budget[c].(map[string]any)
		if !ok {
			missing = append(missing, "budget."+c)
			continue
		}
		for _, field := range []string{"tokens", "turns"} {
			if cp[field] == nil {
				missing = append(missing, "budget."+c+"."+field)
			}
		}
		if paid != "" && cp["usd"] == nil {
			missing = append(missing, "budget."+c+".usd (endpoint "+paid+" is paid)")
		}
	}
	if len(missing) > 0 {
		return &CapsError{File: file, Missing: missing, Paid: paid != ""}
	}
	return nil
}

// CheckGates refuses overrides that mode doesn't allow (spec §7.2). No override may touch a hard
// approval point. An override may only tighten, to stop; the exceptions are design: auto and ui: auto
// (spec §7.1: they stop in every mode unless the operator says otherwise), and only in unattended mode.
func (f *Factory) CheckGates(mode gungnir.Mode) error {
	for _, g := range sortedKeys(f.Gates) {
		switch v := f.Gates[g]; {
		case g.Hard():
			return fmt.Errorf("gates.%s: %s is a hard approval point, and no config can override it", g, g)
		case v == "auto" && g != gungnir.GateDesign && g != gungnir.GateUI:
			return fmt.Errorf("gates.%s: an override can only set stop; design: auto and ui: auto in unattended mode are the exceptions", g)
		case v == "auto" && mode != gungnir.ModeUnattended:
			return fmt.Errorf("gates.%s: auto is allowed only in unattended mode, not %s", g, mode)
		}
	}
	return nil
}

// checkSandbox refuses a real agent without a sandbox: an adapter for a real tool never runs on the
// host (spec §6), and a sandbox that names the host's root or lists a path twice is ambiguous.
func (f *Factory) checkSandbox(ad Adapters) error {
	if j := f.Budget.Journal; j != "" && (!filepath.IsAbs(j) || filepath.Clean(j) != j) {
		return fmt.Errorf("budget.journal %q must be a clean, absolute path", j)
	}
	if f.Skills.PrivateDir != "" && !filepath.IsAbs(f.Skills.PrivateDir) {
		return fmt.Errorf("skills.private_dir %q must be an absolute path", f.Skills.PrivateDir)
	}
	if r := f.Realms; r != nil && (!filepath.IsAbs(r.Dir) || filepath.Clean(r.Dir) != r.Dir || r.Dir == "/") {
		return fmt.Errorf("realms.dir %q must be a clean, absolute path, and not the root", r.Dir)
	}
	if g := f.Graphs; g != nil && (!filepath.IsAbs(g.Dir) || filepath.Clean(g.Dir) != g.Dir || g.Dir == "/") {
		return fmt.Errorf("graphs.dir %q must be a clean, absolute path, and not the root", g.Dir)
	}
	if err := f.checkLibraries(); err != nil {
		return err
	}
	if g := f.Grader; g != nil {
		if err := g.check(); err != nil {
			return err
		}
	}
	if f.Sandbox == nil {
		for _, r := range sortedKeys(f.Roles) {
			if agent := f.Roles[r].Agent; agent != "" && ad.SandboxOnly(agent) {
				return fmt.Errorf("role %s runs on %s, which runs only in a sandbox; add a sandbox section (spec §6)", r, agent)
			}
		}
		return nil
	}
	seen := map[string]bool{}
	for _, m := range f.Sandbox.Mounts {
		for _, p := range []string{m.Host, m.Engine} {
			if !filepath.IsAbs(p) || filepath.Clean(p) != p {
				return fmt.Errorf("sandbox.mounts: %q must be a clean, absolute path", p)
			}
			if p == "/" {
				return fmt.Errorf("sandbox.mounts: the root %q is too wide", p)
			}
		}
		if seen[m.Host] {
			return fmt.Errorf("sandbox.mounts: host %q is listed twice", m.Host)
		}
		seen[m.Host] = true
	}
	return nil
}

// NoLimit is the value of grader.memory that asks for no memory limit.
const NoLimit = "none"

// Limits returns the memory and CPU limits to give the grader's container: "" and 0 mean no limit. An
// operator on an engine that cannot apply limits (rootless Podman with no cgroup delegation) writes
// `memory: none` and `cpus: 0`. Writing it is the choice; the factory never picks it for them.
func (g *Grader) Limits() (memory string, cpus int) {
	if g.Memory == NoLimit {
		return "", g.CPUs
	}
	return g.Memory, g.CPUs
}

// check refuses a grader with a folder that is not clean and absolute, one folder inside the other (a
// hidden suite inside a folder an agent may be given, or the reverse), or a limit that is not positive.
func (g *Grader) check() error {
	for _, d := range []struct{ name, path string }{{"tasks_dir", g.TasksDir}, {"suite_dir", g.SuiteDir}} {
		if !filepath.IsAbs(d.path) || filepath.Clean(d.path) != d.path || d.path == "/" {
			return fmt.Errorf("grader.%s %q must be a clean, absolute path, and not the root", d.name, d.path)
		}
	}
	if g.TasksDir == g.SuiteDir || strings.HasPrefix(g.TasksDir, g.SuiteDir+"/") || strings.HasPrefix(g.SuiteDir, g.TasksDir+"/") {
		return fmt.Errorf("grader: tasks_dir %q and suite_dir %q must be two folders, neither inside the other", g.TasksDir, g.SuiteDir)
	}
	if g.Timeout <= 0 {
		return fmt.Errorf("grader.timeout must be positive")
	}
	return nil
}

func sortedKeys[K ~string, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// The bounds of the inactivity of a role and of an endpoint.
const (
	minInactivity = 30 * time.Second
	maxInactivity = time.Hour
)

// checkInactivity refuses a role whose inactivity is not a duration from 30s to 1h. Unset is fine.
func (f *Factory) checkInactivity() error {
	for _, name := range sortedKeys(f.Roles) {
		if err := checkInactivity("roles."+name+".", f.Roles[name].Inactivity); err != nil {
			return err
		}
	}
	return nil
}

// checkInactivity refuses an inactivity that is set and not a duration from 30s to 1h. prefix is what stands before the
// key in the message.
func checkInactivity(prefix, v string) error {
	if v == "" {
		return nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < minInactivity || d > maxInactivity {
		return fmt.Errorf("%sinactivity must be a duration between 30s and 1h, got %q", prefix, v)
	}
	return nil
}

// checkLibraries refuses a library with a name that is not a library name or a dir that is not clean, absolute and
// not the root, a params key or a default_graph that is not a graph ref. The kinds of the values in params are
// the resolver's to check, against the parameters the graph declares.
func (f *Factory) checkLibraries() error {
	for _, name := range sortedKeys(f.Libraries) {
		if !gungnir.ValidRealm(name) {
			return fmt.Errorf("libraries.%s: %q is not a library name (lower case words joined by dashes)", name, name)
		}
		if d := f.Libraries[name].Dir; !filepath.IsAbs(d) || filepath.Clean(d) != d || d == "/" {
			return fmt.Errorf("libraries.%s.dir %q must be a clean, absolute path, and not the root", name, d)
		}
	}
	for _, ref := range sortedKeys(f.Params) {
		if _, err := ParseRef(ref); err != nil {
			return fmt.Errorf("params key %q is not a graph reference: %w", ref, err)
		}
	}
	if g := f.DefaultGraph; g != "" {
		if _, err := ParseRef(g); err != nil {
			return fmt.Errorf("default_graph %q is not a graph reference: %w", g, err)
		}
	}
	return nil
}

var workspaceName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// ValidWorkspace reports whether name can name a workspace: it starts with a lower case letter, holds lower case
// letters, digits and dashes, is 32 characters at most, and is neither "a" nor "api", which the dashboard's paths use.
func ValidWorkspace(name string) bool {
	return workspaceName.MatchString(name) && name != "a" && name != "api"
}
