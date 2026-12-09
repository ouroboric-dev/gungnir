package schema

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

const (
	hexA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hexB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hexC = "cccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccccc"
	c40a = "1111111111111111111111111111111111111111"
	c40b = "2222222222222222222222222222222222222222"
)

func sampleProcess() Process {
	return Process{
		Schema: string(ContractProcess), Graph: "voluspa/software", Version: "1.0.0",
		Parts: []ProcessPart{
			{Ref: "jormungandr/plan", Level: LevelStep, Version: "1.0.0", Commit: c40a, SHA256: hexA},
			{Ref: "voluspa/software", Level: LevelGraph, Version: "1.0.0", Commit: c40a, SHA256: hexB},
		},
		Params: []ProcessParam{
			{Path: "tasks.implement.attempts", Value: 3, Layer: "part"},
			{Path: "tasks.implement.steps", Value: []string{"a", "b"}, Layer: "graph"},
			{Path: "tasks.implement.timeout", Value: 10 * time.Minute, Layer: "factory"},
		},
		Sources:    map[string][]string{"plan": {"voluspa/software", "jormungandr/plan"}},
		FlatSHA256: hexC, SkillsSHA256: hexA,
	}
}

func sealed(p Process) Process {
	p.Fingerprint = ProcessFingerprint(p)
	return p
}

func TestTheFingerprintIsTheProcessNotWhereItCameFrom(t *testing.T) {
	base := sampleProcess()
	fp := ProcessFingerprint(base)
	if len(fp) != 64 {
		t.Fatalf("ProcessFingerprint = %q; want 64 hex characters", fp)
	}
	if again := ProcessFingerprint(sampleProcess()); again != fp {
		t.Errorf("the same process gave %s then %s", fp, again)
	}

	// What it ignores: commits, versions, layers, the top graph's name, local, sources, and the order given.
	moved := sampleProcess()
	moved.Version, moved.Local, moved.Graph = "2.0.0", true, "voluspa/other"
	moved.Sources = map[string][]string{}
	moved.Parts[0].Commit, moved.Parts[1].Commit, moved.Parts[1].Version = c40b, "", "9.9.9"
	moved.Params[0].Layer, moved.Params[1].Layer, moved.Params[2].Layer = "run", "run", "run"
	moved.Parts[0], moved.Parts[1] = moved.Parts[1], moved.Parts[0]
	moved.Params[0], moved.Params[2] = moved.Params[2], moved.Params[0]
	if got := ProcessFingerprint(moved); got != fp {
		t.Errorf("a change of commit, version, layer or order changed the fingerprint: %s, want %s", got, fp)
	}

	// What it holds: each change gives another fingerprint.
	changes := map[string]func(*Process){
		"a part hash":     func(p *Process) { p.Parts[0].SHA256 = hexC },
		"a part ref":      func(p *Process) { p.Parts[0].Ref = "jormungandr/design" },
		"a part level":    func(p *Process) { p.Parts[0].Level = LevelLoop },
		"a dropped part":  func(p *Process) { p.Parts = p.Parts[:1] },
		"an int value":    func(p *Process) { p.Params[0].Value = 4 },
		"a list value":    func(p *Process) { p.Params[1].Value = []string{"a", "c"} },
		"a duration":      func(p *Process) { p.Params[2].Value = 11 * time.Minute },
		"a param path":    func(p *Process) { p.Params[0].Path = "tasks.implement.tries" },
		"a dropped param": func(p *Process) { p.Params = p.Params[1:] },
		"the flat hash":   func(p *Process) { p.FlatSHA256 = hexA },
		"the skills hash": func(p *Process) { p.SkillsSHA256 = hexB },
	}
	for name, change := range changes {
		p := sampleProcess()
		change(&p)
		if got := ProcessFingerprint(p); got == fp {
			t.Errorf("%s did not change the fingerprint", name)
		}
	}

	// A value is the same value however it was decoded or typed.
	for name, v := range map[string]any{"float": float64(3), "int64": int64(3), "int": 3} {
		p := sampleProcess()
		p.Params[0].Value = v
		if got := ProcessFingerprint(p); got != fp {
			t.Errorf("the value 3 as %s changed the fingerprint", name)
		}
	}
	p := sampleProcess()
	p.Params[1].Value = []any{"a", "b"}
	p.Params[2].Value = "10m0s"
	if got := ProcessFingerprint(p); got != fp {
		t.Errorf("a decoded list and a duration string changed the fingerprint")
	}
}

func TestProcessFingerprintLines(t *testing.T) {
	// A fixed process has a fixed fingerprint: the line format of spec 3.8, pinned.
	p := Process{
		Parts:      []ProcessPart{{Ref: "l/p", Level: LevelStep, SHA256: hexA}},
		Params:     []ProcessParam{{Path: "n.x", Value: "s", Layer: "run"}},
		FlatSHA256: hexB, SkillsSHA256: hexC,
	}
	text := "part steps l/p " + hexA + "\nparam n.x \"s\"\nflat " + hexB + "\nskills " + hexC + "\n"
	if want := sha(text); ProcessFingerprint(p) != want {
		t.Errorf("ProcessFingerprint = %s; want the hash of %q", ProcessFingerprint(p), text)
	}
}

func TestAProcessRecordValidates(t *testing.T) {
	good := sealed(sampleProcess())
	good.Params[2].Value = "10m0s" // a record holds a duration as its string
	good = sealed(good)
	raw, err := json.Marshal(good)
	if err != nil {
		t.Fatal(err)
	}
	if err := Validate(ContractProcess, raw); err != nil {
		t.Fatalf("Validate = %v", err)
	}
	got, err := Decode[Process](ContractProcess, raw)
	if err != nil {
		t.Fatalf("Decode = %v", err)
	}
	if got.Fingerprint != good.Fingerprint || got.Graph != "voluspa/software" || len(got.Parts) != 2 || len(got.Params) != 3 {
		t.Errorf("Decode = %+v", got)
	}
	for _, key := range []string{"schema", "graph", "version", "local", "parts", "params", "sources", "flat_sha256", "skills_sha256", "fingerprint", `"ref"`, `"level"`, `"commit"`, `"sha256"`, `"path"`, `"value"`, `"layer"`} {
		if !strings.Contains(string(raw), strings.Trim(key, `"`)+`"`) {
			t.Errorf("the record has no key %s", key)
		}
	}

	swap := func(f func(*Process)) []byte {
		p := sampleProcess()
		p.Params[2].Value = "10m0s"
		f(&p)
		p.Fingerprint = ProcessFingerprint(p)
		b, _ := json.Marshal(p)
		return b
	}
	bad := map[string][]byte{
		"parts out of order":   swap(func(p *Process) { p.Parts[0], p.Parts[1] = p.Parts[1], p.Parts[0] }),
		"a part twice":         swap(func(p *Process) { p.Parts[1] = p.Parts[0] }),
		"params out of order":  swap(func(p *Process) { p.Params[0], p.Params[1] = p.Params[1], p.Params[0] }),
		"a param twice":        swap(func(p *Process) { p.Params[1].Path = p.Params[0].Path }),
		"a short commit":       swap(func(p *Process) { p.Parts[0].Commit = "abc" }),
		"no commit, not local": swap(func(p *Process) { p.Parts[0].Commit = "" }),
		"a short part hash":    swap(func(p *Process) { p.Parts[0].SHA256 = "ab" }),
		"an upper-case flat":   swap(func(p *Process) { p.FlatSHA256 = strings.ToUpper(hexA) }),
		"a level of realms":    swap(func(p *Process) { p.Parts[0].Level = "realms" }),
		"a layer of the moon":  swap(func(p *Process) { p.Params[0].Layer = "moon" }),
		"a float value":        []byte(strings.Replace(string(raw), `"value":3`, `"value":3.5`, 1)),
		"an object value":      []byte(strings.Replace(string(raw), `"value":3`, `"value":{}`, 1)),
		"another schema":       []byte(strings.Replace(string(raw), "ygg.process/v1", "ygg.process/v2", 1)),
		"an unknown key":       []byte(strings.Replace(string(raw), `"local"`, `"extra":1,"local"`, 1)),
		"a wrong fingerprint":  []byte(strings.Replace(string(raw), got.Fingerprint, hexA, 1)),
		"a changed flat hash":  []byte(strings.Replace(string(raw), hexC, hexB, 1)),
	}
	for name, doc := range bad {
		if _, err := Decode[Process](ContractProcess, doc); err == nil {
			t.Errorf("%s: Decode accepted it", name)
		}
	}

	// A local record may hold a part with no commit.
	local := sampleProcess()
	local.Params[2].Value = "10m0s"
	local.Local, local.Parts[0].Commit = true, ""
	local.Fingerprint = ProcessFingerprint(local)
	b, _ := json.Marshal(local)
	if _, err := Decode[Process](ContractProcess, b); err != nil {
		t.Errorf("a local record with an empty commit: %v", err)
	}
}

func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// A library's layout is <library>/<level>/<part>, so one ref may be a step and a graph: parts are ordered by
// (ref, level), and only an equal pair is a repeat.
func TestAProcessMayHoldOneRefAtTwoLevels(t *testing.T) {
	p := sampleProcess()
	p.Params[2].Value = "10m0s"
	p.Parts = []ProcessPart{
		{Ref: "jormungandr/plan", Level: LevelGraph, Version: "1.0.0", Commit: c40a, SHA256: hexC},
		{Ref: "jormungandr/plan", Level: LevelStep, Version: "1.0.0", Commit: c40a, SHA256: hexA},
		{Ref: "voluspa/software", Level: LevelGraph, Version: "1.0.0", Commit: c40a, SHA256: hexB},
	}
	p.Fingerprint = ProcessFingerprint(p)
	raw, _ := json.Marshal(p)
	if _, err := Decode[Process](ContractProcess, raw); err != nil {
		t.Fatalf("the same ref at graphs then steps: %v", err)
	}
	swapped := p
	swapped.Parts = []ProcessPart{p.Parts[1], p.Parts[0], p.Parts[2]}
	swapped.Fingerprint = ProcessFingerprint(swapped)
	if swapped.Fingerprint != p.Fingerprint {
		t.Error("the order of parts changed the fingerprint")
	}
	raw, _ = json.Marshal(swapped)
	if _, err := Decode[Process](ContractProcess, raw); err == nil {
		t.Error("the same ref at steps then graphs (out of order) was accepted")
	}
	same := p
	same.Parts = []ProcessPart{p.Parts[1], p.Parts[1]}
	same.Fingerprint = ProcessFingerprint(same)
	raw, _ = json.Marshal(same)
	if _, err := Decode[Process](ContractProcess, raw); err == nil {
		t.Error("the same ref at the same level twice was accepted")
	}
}
