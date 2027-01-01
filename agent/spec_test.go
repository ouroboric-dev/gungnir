package agent

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

func testRegistry() Registry {
	return Registry{{Name: "alpha", API: schema.APIOpenAI, Program: "alpha-cli", SandboxOnly: true}, {Name: "beta"}}
}

// madeFor is an adapter that keeps what it was made from.
type madeFor struct {
	settings Settings
	place    Place
	env      Env
}

func (madeFor) Name() string { return "alpha" }
func (madeFor) Run(context.Context, gungnir.Task) (gungnir.Result, error) {
	return gungnir.Result{}, nil
}
func (m madeFor) ReadsImages() bool { return m.place.Images }

func TestAnAdapterIsMadeForAPlace(t *testing.T) {
	alpha := Spec{Name: "alpha", API: schema.APIOpenAI, Program: "alpha-cli",
		New: func(s Settings, p Place, env Env) (gungnir.Agent, error) {
			if p.Kind == schema.EndpointOpenRouter && len(p.Efforts) == 0 {
				return nil, errors.New("give the model its efforts")
			}
			return madeFor{s, p, env}, nil
		},
		ReadsImages: func(p Place) bool { return p.Images },
		Remarks: func(p Place) []string {
			if p.Kind == OwnEndpoint {
				return []string{"no maker shows in the name " + p.Model}
			}
			return nil
		},
	}
	settings := Settings{Inactivity: "10m", Options: map[string]any{"a": 1}}
	place := Place{Kind: OwnEndpoint, Model: "glm-5-q8", Context: 262144, Output: 32768, Images: true, Efforts: []string{"low", "off"}, Effort: "off"}
	a, err := alpha.Make(settings, place, Env{Privacy: "strict", ConfigDir: "/c"})
	if err != nil {
		t.Fatal(err)
	}
	if got := a.(madeFor); !reflect.DeepEqual(got.place, place) || !reflect.DeepEqual(got.settings, settings) || got.env.Privacy != "strict" {
		t.Errorf("made from %+v", got)
	}
	// What the adapter says before it is made is what it says once it is.
	if alpha.ReadsImages(place) != a.(gungnir.ImageReader).ReadsImages() {
		t.Error("ReadsImages differs")
	}
	if got := alpha.Remarks(place); len(got) != 1 {
		t.Errorf("Remarks() = %q", got)
	}
	if _, err := alpha.Make(Settings{}, Place{Kind: schema.EndpointOpenRouter, Model: "m"}, Env{}); err == nil {
		t.Error("a place that the adapter refuses made one")
	}

	// The scripted adapter speaks no protocol, so it needs no place.
	r := Registry{alpha, {Name: "scripted", New: func(Settings, Place, Env) (gungnir.Agent, error) { return madeFor{}, nil }}}
	for name, want := range map[string]bool{"alpha": true, "scripted": false} {
		if s, _ := r.Find(name); s.NeedsPlace() != want {
			t.Errorf("%s: NeedsPlace() = %v, want %v", name, s.NeedsPlace(), want)
		}
	}
}

func TestMakeChecksThePlace(t *testing.T) {
	made := 0
	newOne := func(_ Settings, p Place, _ Env) (gungnir.Agent, error) {
		made++
		return madeFor{place: p}, nil
	}
	served := Spec{Name: "alpha", API: schema.APIOpenAI, Program: "alpha-cli", SandboxOnly: true, New: newOne}
	scripted := Spec{Name: "scripted", New: newOne}
	efforts := []string{"low", "high"}
	for name, c := range map[string]struct {
		spec  Spec
		place Place
		want  string // "" means that the adapter is made
	}{
		"claude":                     {served, Place{Kind: schema.EndpointClaude, Model: "opus"}, ""},
		"openrouter, an effort":      {served, Place{Kind: schema.EndpointOpenRouter, Model: "a/m", Efforts: efforts, Effort: "high"}, ""},
		"an own endpoint, no effort": {served, Place{Kind: OwnEndpoint, Model: "m"}, ""},
		"no place and none needed":   {scripted, Place{}, ""},
		"no kind":                    {served, Place{Model: "m"}, `alpha: the kind of the endpoint is ""`},
		"the operator's own name":    {served, Place{Kind: "home", Model: "m"}, `alpha: the kind of the endpoint is "home"`},
		"no model":                   {served, Place{Kind: OwnEndpoint}, "alpha: the place names no model"},
		"no place at all":            {served, Place{}, "alpha: "},
		"no effort chosen":           {served, Place{Kind: OwnEndpoint, Model: "m", Efforts: efforts}, "alpha: the model takes the efforts low, high, and none is chosen"},
		"an effort that is not one":  {served, Place{Kind: OwnEndpoint, Model: "m", Efforts: efforts, Effort: "off"}, `alpha: the effort "off" is not one that the model takes`},
		"an effort where none is":    {served, Place{Kind: OwnEndpoint, Model: "m", Effort: "low"}, `alpha: the effort "low" is not one that the model takes`},
		"a place that nobody needs":  {scripted, Place{Kind: OwnEndpoint, Model: "m"}, "scripted: asks no model, so it takes no place"},
		"a program with no protocol": {Spec{Name: "next", Program: "next-cli", New: newOne}, Place{}, "next: runs the program next-cli and names no protocol"},
	} {
		t.Run(name, func(t *testing.T) {
			made = 0
			a, err := c.spec.Make(Settings{}, c.place, Env{})
			if c.want == "" {
				if err != nil || made != 1 || !reflect.DeepEqual(a.(madeFor).place, c.place) {
					t.Errorf("Make() = %+v, %v", a, err)
				}
				return
			}
			if err == nil || !strings.HasPrefix(err.Error(), c.want) || a != nil || made != 0 {
				t.Errorf("Make() = %v, %v and New was called %d times; want the refusal %q before New", a, err, made, c.want)
			}
		})
	}
}

// An adapter is told the kind of an endpoint, and never the name that the operator gave it.
func TestTheKindOfAnEndpoint(t *testing.T) {
	for name, want := range map[string]string{"claude": "claude", "openrouter": "openrouter", "home": OwnEndpoint, "own": OwnEndpoint} {
		if got := KindOf(name); got != want {
			t.Errorf("KindOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestFindUnknown(t *testing.T) {
	r := testRegistry()
	if s, ok := r.Find("beta"); !ok || s.Name != "beta" {
		t.Errorf("Find(beta) = %+v, %v", s, ok)
	}
	if s, ok := r.Find("codex"); ok || s.Name != "" {
		t.Errorf("Find(codex) = %+v, %v, want the zero Spec and false", s, ok)
	}
}

func TestRegistryAnswersTheSchema(t *testing.T) {
	r := testRegistry()
	if !r.Known("alpha") || r.Known("codex") || !slices.Equal(r.Names(), []string{"alpha", "beta"}) {
		t.Error("Known or Names is wrong")
	}
	if !r.SandboxOnly("alpha") || r.SandboxOnly("beta") || !r.SandboxOnly("codex") {
		t.Error("SandboxOnly is wrong")
	}
}

func TestRegistryChecksOptionsAgainstTheSpec(t *testing.T) {
	doc, err := jsonschema.UnmarshalJSON(strings.NewReader(`{"type": "object", "properties": {"script": {"type": "string", "minLength": 1}}, "required": ["script"], "additionalProperties": false}`))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("https://example.com/o.json", doc); err != nil {
		t.Fatal(err)
	}
	r := Registry{{Name: "scripted", Options: c.MustCompile("https://example.com/o.json")}, {Name: "opencode"}}
	for name, tc := range map[string]struct {
		role schema.Role
		want string // "" means no error
	}{
		"a good block":                 {schema.Role{Agent: "scripted", Options: map[string]any{"script": "s.yaml"}}, ""},
		"an unknown key":               {schema.Role{Agent: "scripted", Options: map[string]any{"script": "s", "x": 1}}, `options: unknown key "x"`},
		"a yaml int where a string is": {schema.Role{Agent: "scripted", Options: map[string]any{"script": 3}}, "options: script must be a string"},
		"a missing key":                {schema.Role{Agent: "scripted"}, "options: missing script"},
		"none on a spec with none":     {schema.Role{Agent: "opencode"}, ""},
		"some on a spec with none":     {schema.Role{Agent: "opencode", Options: map[string]any{"b": 1, "a": 2}}, `opencode takes no options (got "a", "b")`},
		"an agent it does not know":    {schema.Role{Agent: "codex", Options: map[string]any{"a": 1}}, ""},
	} {
		err := r.CheckOptions(tc.role)
		switch {
		case tc.want == "" && err != nil:
			t.Errorf("%s: %v", name, err)
		case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
			t.Errorf("%s: err = %v, want %q", name, err, tc.want)
		}
	}
}
