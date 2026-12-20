package schema

import (
	"strings"
	"testing"
)

func TestFactoryNamesLibrariesAndParams(t *testing.T) {
	y := factoryHead + `libraries:
  voluspa: { dir: /home/op/voluspa }
  mine: { dir: /home/op/my-parts, writable: true }
params:
  voluspa/software: { attempts: 4, nested: { a: [1, 2] } }
default_graph: voluspa/software
`
	f, err := ParseFactory("factory.yaml", []byte(y), ad)
	if err != nil {
		t.Fatalf("ParseFactory() = %v", err)
	}
	if f.Libraries["voluspa"] != (LibraryDir{Dir: "/home/op/voluspa"}) || f.Libraries["mine"] != (LibraryDir{Dir: "/home/op/my-parts", Writable: true}) {
		t.Errorf("Libraries = %+v", f.Libraries)
	}
	if got := f.Params["voluspa/software"]["attempts"]; got != 4 {
		t.Errorf("Params attempts = %#v", got)
	}
	if f.DefaultGraph != "voluspa/software" {
		t.Errorf("DefaultGraph = %q", f.DefaultGraph)
	}
	if f, err := ParseFactory("factory.yaml", []byte(factoryHead), ad); err != nil || f.Libraries != nil || f.Params != nil || f.DefaultGraph != "" {
		t.Errorf("a config with none of them = %+v, %v", f, err)
	}
	for name, c := range map[string]struct{ y, want string }{
		"a relative folder":         {"libraries:\n  voluspa: { dir: voluspa }\n", "libraries.voluspa.dir"},
		"a folder that isn't clean": {"libraries:\n  voluspa: { dir: /home/op/../op/v }\n", "libraries.voluspa.dir"},
		"the root":                  {"libraries:\n  voluspa: { dir: / }\n", "libraries.voluspa.dir"},
		"no folder":                 {"libraries:\n  voluspa: {}\n", "voluspa"},
		"an unknown field":          {"libraries:\n  voluspa: { dir: /v, url: x }\n", "url"},
		"a bad library name":        {"libraries:\n  Voluspa: { dir: /v }\n", "libraries.Voluspa"},
		"a name with an underscore": {"libraries:\n  my_parts: { dir: /v }\n", "libraries.my_parts"},
		"a params key not a ref":    {"params:\n  software: { attempts: 4 }\n", `params key "software"`},
		"a params key with --":      {"params:\n  voluspa/a--b: { attempts: 4 }\n", `params key "voluspa/a--b"`},
		"params that is no map":     {"params:\n  voluspa/software: 4\n", "/params/voluspa"},
		"a default graph not a ref": {"default_graph: software\n", `default_graph "software"`},
	} {
		_, err := ParseFactory("factory.yaml", []byte(factoryHead+c.y), ad)
		if err == nil {
			t.Errorf("%s: ParseFactory() = nil error", name)
		} else if !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "no complete budget caps") {
			t.Errorf("%s: %v, want it to name %q", name, err, c.want)
		}
	}
	_, err = ParseFactory("factory.yaml", []byte(factoryHead+"libraries:\n  voluspa: { dir: /v/../w }\n"), ad)
	if err == nil || !strings.Contains(err.Error(), "must be a clean, absolute path, and not the root") {
		t.Errorf("the dir rule's wording: %v", err)
	}
}
