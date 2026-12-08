package schema

import (
	"encoding/json"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// graphNames reads graph.schema.json and returns the node kinds it allows and every key it allows on a node or a
// reviewer, each sorted. It starts at the graph's nodes and follows every definition a node can be (today the node,
// the body node and the reviewer), so a kind or a key that the schema gains is found without a list written here.
func graphNames(t *testing.T) (kinds, keys []string) {
	t.Helper()
	raw, err := fs.ReadFile(SchemaFS(), "graph.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	defs, _ := doc["$defs"].(map[string]any)
	add := func(list *[]string, v any) {
		if s, ok := v.(string); ok && !slices.Contains(*list, s) {
			*list = append(*list, s)
		}
	}
	seen := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		s, ok := v.(map[string]any)
		if !ok {
			return
		}
		if ref, ok := s["$ref"].(string); ok {
			name, local := strings.CutPrefix(ref, "#/$defs/")
			if !local {
				t.Fatalf("graph.schema.json: the walk does not follow the reference %q", ref)
			}
			if !seen[name] {
				seen[name] = true
				walk(defs[name])
			}
		}
		props, _ := s["properties"].(map[string]any)
		for key, sub := range props {
			add(&keys, key)
			if m, _ := sub.(map[string]any); key == "kind" && m != nil {
				add(&kinds, m["const"])
				values, _ := m["enum"].([]any)
				for _, k := range values {
					add(&kinds, k)
				}
			}
			walk(sub)
		}
		walk(s["items"])
		for _, k := range []string{"oneOf", "anyOf", "allOf"} {
			list, _ := s[k].([]any)
			for _, sub := range list {
				walk(sub)
			}
		}
	}
	top, _ := doc["properties"].(map[string]any)
	walk(top["nodes"])
	slices.Sort(kinds)
	slices.Sort(keys)

	// The walk found the three definitions, and a name only each of them holds.
	for _, def := range []string{"node", "bodyNode", "reviewer"} {
		if !seen[def] {
			t.Fatalf("graph.schema.json: the walk did not reach the definition %s", def)
		}
	}
	for _, key := range []string{"id", "kind", "nodes", "reviewers", "render", "realm", "max_tokens"} {
		if !slices.Contains(keys, key) {
			t.Fatalf("graph.schema.json: the walk did not find the key %s", key)
		}
	}
	for _, k := range []NodeKind{KindExec, KindAgent, KindGate, KindMerge, KindPointer, KindLoop, KindForeach,
		KindPublish, KindTasks, KindInit, KindFanout, KindGrade} {
		if !slices.Contains(kinds, string(k)) {
			t.Fatalf("graph.schema.json: the walk did not find the kind %s", k)
		}
	}
	return kinds, keys
}

func TestEveryNameOfTheGraphContractHasItsSentence(t *testing.T) {
	kinds, keys := graphNames(t)
	for _, kind := range append(kinds, KindReviewer) {
		if AboutKind(kind) == "" {
			t.Errorf("AboutKind(%q) = \"\"; the kind has no sentence", kind)
		}
	}
	for _, key := range keys {
		if AboutField(key) == "" {
			t.Errorf("AboutField(%q) = \"\"; the key has no sentence", key)
		}
	}
	for _, name := range BuiltinSources() {
		if AboutSource(name) == "" {
			t.Errorf("AboutSource(%q) = \"\"; the source has no sentence", name)
		}
	}
	for _, c := range Contracts() {
		if _, ok := c.SchemaFile(); ok && AboutContract(c) == "" {
			t.Errorf("AboutContract(%q) = \"\"; the contract has a schema file and no sentence", c)
		}
	}

	// A name of one list is no name of another, and an unknown name has no sentence.
	for _, unknown := range []string{"", "shell", "nope", SourceBrief, "prompt", string(ContractPlan)} {
		if got := AboutKind(unknown); got != "" {
			t.Errorf("AboutKind(%q) = %q; want \"\"", unknown, got)
		}
	}
	for _, unknown := range []string{"", "nope", "name", "version", string(KindExec), SourceBrief, string(ContractPlan)} {
		if got := AboutField(unknown); got != "" {
			t.Errorf("AboutField(%q) = %q; want \"\"", unknown, got)
		}
	}
	for _, unknown := range []string{"", "nope", string(KindExec), "prompt", string(ContractPlan)} {
		if got := AboutSource(unknown); got != "" {
			t.Errorf("AboutSource(%q) = %q; want \"\"", unknown, got)
		}
	}
	for _, unknown := range []Contract{"", "ygg.nothing/v1", "plan.schema.json", "graph.schema.json", Contract(KindExec)} {
		if got := AboutContract(unknown); got != "" {
			t.Errorf("AboutContract(%q) = %q; want \"\"", unknown, got)
		}
	}
}

func TestASentenceIsOneShortLine(t *testing.T) {
	kinds, keys := graphNames(t)
	sentences := map[string]string{}
	for _, kind := range append(kinds, KindReviewer) {
		sentences["the kind "+kind] = AboutKind(kind)
	}
	for _, key := range keys {
		sentences["the key "+key] = AboutField(key)
	}
	for _, name := range BuiltinSources() {
		sentences["the source "+name] = AboutSource(name)
	}
	if len(sentences) < len(kinds)+len(keys)+len(BuiltinSources()) {
		t.Fatalf("%d sentences for %d kinds, %d keys and %d sources", len(sentences), len(kinds), len(keys), len(BuiltinSources()))
	}
	for _, name := range slices.Sorted(maps.Keys(sentences)) {
		if fault := sentenceFault(sentences[name]); fault != "" {
			t.Errorf("%s: the sentence %s: %q", name, fault, sentences[name])
		}
	}

	// The rules bite: each of these breaks one of them.
	for name, bad := range map[string]string{
		"no sentence":            "",
		"201 characters":         strings.Repeat("a", 200) + ".",
		"no full stop":           "Runs a command",
		"two lines":              "Runs a command.\nIt has no shell.",
		"a tab":                  "Runs a\tcommand.",
		"a space at the end":     "Runs a command. ",
		"two spaces":             "Runs a  command.",
		"a name in backticks":    "Runs the command of `run`.",
		"a name in quotes":       "Runs the command of \"run\".",
		"bold":                   "Runs a **command**.",
		"an element":             "Runs a <b>command</b>.",
		"a person":               "Runs the command the founder chose.",
		"a person, with capital": "The Founder approves here.",
	} {
		if sentenceFault(bad) == "" {
			t.Errorf("%s: sentenceFault(%q) = \"\"; want a fault", name, bad)
		}
	}
	if fault := sentenceFault(strings.Repeat("é", 199) + "."); fault != "" {
		t.Errorf("a sentence of 200 characters %s; the limit counts characters, not bytes", fault)
	}
}

// sentenceFault says what is wrong with a sentence of AboutKind, AboutField or AboutSource, and "" when nothing is:
// it is one line of plain text of at most 200 characters, it ends with a full stop and it names no person.
func sentenceFault(s string) string {
	switch {
	case s == "":
		return "is empty"
	case utf8.RuneCountInString(s) > 200:
		return "has more than 200 characters"
	case !strings.HasSuffix(s, "."):
		return "does not end with a full stop"
	case strings.ContainsAny(s, "\n\r\t") || s != strings.TrimSpace(s) || strings.Contains(s, "  "):
		return "is not one line with single spaces"
	case strings.ContainsAny(s, "`\"*<>[]{}"):
		// The page writes a sentence as it is, so it holds no markup and no quoted name.
		return "holds markup or a quote"
	}
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r < 'a' || r > 'z' }) {
		if word == "founder" || word == "founders" {
			return "names a person"
		}
	}
	return ""
}

// About gives the four maps whole: the sentence of every name the lists hold, and no other name, so a client that
// fills a store's about writes no list of its own.
func TestAboutHoldsEveryNameAndNoOther(t *testing.T) {
	kinds, keys := graphNames(t)
	want := GraphStoreAbout{Kinds: map[string]string{}, Fields: map[string]string{}, Sources: map[string]string{}, Contracts: map[string]string{}}
	for _, kind := range append(kinds, KindReviewer) {
		want.Kinds[kind] = AboutKind(kind)
	}
	for _, key := range keys {
		want.Fields[key] = AboutField(key)
	}
	for _, name := range BuiltinSources() {
		want.Sources[name] = AboutSource(name)
	}
	for _, c := range Contracts() {
		if _, ok := c.SchemaFile(); ok {
			want.Contracts[string(c)] = AboutContract(c)
		}
	}
	got := About()
	for name, pair := range map[string][2]map[string]string{
		"kinds": {got.Kinds, want.Kinds}, "fields": {got.Fields, want.Fields},
		"sources": {got.Sources, want.Sources}, "contracts": {got.Contracts, want.Contracts},
	} {
		if !maps.Equal(pair[0], pair[1]) {
			t.Errorf("About().%s has the names %v; want %v, each with its sentence",
				name, slices.Sorted(maps.Keys(pair[0])), slices.Sorted(maps.Keys(pair[1])))
		}
	}

	// Each call gives maps of its own: a caller that changes one changes no sentence.
	got.Kinds[string(KindExec)], got.Fields["run"], got.Sources[SourceBrief] = "changed", "changed", "changed"
	if again := About(); again.Kinds[string(KindExec)] == "changed" || again.Fields["run"] == "changed" || again.Sources[SourceBrief] == "changed" {
		t.Error("a change to the maps of one About() reached the next")
	}
	if AboutKind(string(KindExec)) == "changed" || AboutField("run") == "changed" || AboutSource(SourceBrief) == "changed" {
		t.Error("a change to the maps of About() reached the sentences")
	}
}

func TestAboutContractIsTheSchemasDescription(t *testing.T) {
	checked := 0
	for _, c := range Contracts() {
		name, ok := c.SchemaFile()
		if !ok {
			if got := AboutContract(c); got != "" {
				t.Errorf("AboutContract(%q) = %q; want \"\" for a contract with no schema file", c, got)
			}
			continue
		}
		raw, err := fs.ReadFile(SchemaFS(), name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want, _ := doc["description"].(string)
		if want == "" {
			t.Errorf("%s: the schema of %s has no description", name, c)
			continue
		}
		if got := AboutContract(c); got != want {
			t.Errorf("AboutContract(%q) = %q; want the description of %s, unchanged: %q", c, got, name, want)
		}
		checked++
	}
	if checked == 0 {
		t.Error("no contract has a schema file with a description")
	}
	// The whole description, not a first sentence or a cut: the plan's is three sentences.
	if got := AboutContract(ContractPlan); strings.Count(got, ". ") < 2 || !strings.HasSuffix(got, "optional.") {
		t.Errorf("AboutContract(%q) = %q; want the whole description", ContractPlan, got)
	}
}
