package layers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// hooked is a lint config whose hook check-layers has these args, written as a list of YAML.
func hooked(args string) string {
	return "repos:\n- repo: https://github.com/other/hooks\n  rev: 1.0.0\n  hooks: [{id: other, stages: [manual]}]\n" +
		"- repo: https://github.com/ouroboric-dev/gungnir\n  rev: v0.2.0\n  hooks:\n  - id: check-layers\n    args: " + args + "\n"
}

// hookOf is a tree of two, and the lint config of the lower one.
func hookOf(t *testing.T, config string) *tree {
	return &tree{t: t, repos: map[string]map[string]string{
		hub + "top": {up: parent("", hub+"mid")},
		hub + "mid": {up: parent(hub + "top"), lintConfig: config},
	}}
}

func TestAChildWithNoHook(t *testing.T) {
	for config, want := range map[string]string{
		"no file": "mid:.pre-commit-config.yaml: no .pre-commit-config.yaml, so no check-layers hook; add it with args: [--parent, org/top]",
		"repos:\n- repo: https://github.com/ouroboric-dev/gungnir\n  rev: v0.2.0\n  hooks: [{id: other}]\n": "mid:.pre-commit-config.yaml: no check-layers hook; add it with args: [--parent, org/top]",
		"": "mid:.pre-commit-config.yaml: no check-layers hook; add it with args: [--parent, org/top]",
		// What stands there and is no file is one problem.
		"a link": "mid:.pre-commit-config.yaml: is a symbolic link, and the check follows none",
	} {
		s := hookOf(t, config)
		if got := noted(resolved(t, s.below("top")).Problems); !slices.Equal(got, []string{want}) {
			t.Errorf("%q: %q", config, got)
		}
	}
	// With no name that --parent could have, it goes without.
	other := &tree{t: t, repos: map[string]map[string]string{"https://git.example/org/top": {}, "https://git.example/org/mid": {up: parent("https://git.example/org/top"), lintConfig: "no file"}}}
	o := options(other, checkout(t, "https://git.example/org/top", texts{up: parent("", "https://git.example/org/mid")}))
	o.Children = true
	if got := noted(resolved(t, o).Problems); !slices.Equal(got, []string{"mid:.pre-commit-config.yaml: no .pre-commit-config.yaml, so no check-layers hook; add it with no args"}) {
		t.Errorf("%q", got)
	}
	// Without the check from above nobody asks for it, and the checked repository's own is for its lint to judge.
	s := hookOf(t, "no file")
	expect(t, resolved(t, s.from("top")).Problems)
	expect(t, resolved(t, s.below("mid")).Problems)
	// pre-commit does not read a name that only looks right.
	s.repos[hub+"mid"][".pre-commit-config.yml"] = "another name"
	expect(t, resolved(t, s.below("top")).Problems, "no .pre-commit-config.yaml, so", ".pre-commit-config.yml: the check does not read this name")
}

func TestTheHookOfAChild(t *testing.T) {
	const good = "[--parent, org/top]"
	check := func(config string, want ...string) {
		t.Helper()
		for i := range want {
			want[i] = "mid:.pre-commit-config.yaml: check-layers: " + want[i]
		}
		if got := noted(resolved(t, hookOf(t, config).below("top")).Problems); !slices.Equal(got, want) {
			t.Errorf("%s\nhave %q\nwant %q", config, got, want)
		}
	}
	for args, want := range map[string]string{
		good:                                 "",
		"[--parent=org/top]":                 "",
		"[--children, --parent, ORG/Top]":    "",
		"[--parent=org/top.git, --children]": "",

		"[]":                     "args do not hold --parent org/top",
		"[--children]":           "args do not hold --parent org/top",
		"[--parent]":             "args hold --parent with no value, and not --parent org/top",
		"[--parent, '']":         "args hold --parent with no value, and not --parent org/top",
		"[--parent, org/x]":      "args hold --parent org/x, and not --parent org/top",
		"[--parent, --children]": "args hold --parent --children, and not --parent org/top",
		"[--parent, 'https://github.com/org/top']":    "args hold --parent https://github.com/org/top, and not --parent org/top",
		"[--parent, org/top, --parent, org/top]":      "args hold --parent twice",
		"[--parent, org/top, --parent=org/x]":         "args hold --parent twice",
		"[--parent, org/top, --children, --children]": "args hold --children twice",
		"[--parent, org/top, --repo, org/x]":          `args hold "--repo", "org/x", which do not belong there`,
		"[--parent, org/top, sub/folder]":             `args hold "sub/folder", which does not belong there`,
		"[--parent, org/top, --children=false]":       `args hold "--children=false", which does not belong there`,
		"[--parent, org/top, 5]":                      `args hold 5, which does not belong there`,
		"[--parent, 5]":                               "args hold --parent 5, and not --parent org/top",
		"[--parent, [org/top]]":                       "args hold --parent [org/top], and not --parent org/top",
		// One that may hold a password is not shown.
		"[--parent, 'https://a:secret@github.com/org/top']":              "args hold --parent with an address that the check refuses, and not --parent org/top",
		"[--parent, {secret: secret}]":                                   "args hold --parent with an address that the check refuses, and not --parent org/top",
		"[--parent, org/top, 'https://a:secret@h/x', 'a:secret', '@me']": "args hold an address that the check refuses, an address that the check refuses, an address that the check refuses, which do not belong there",
		"[--parent, org/top, {secret: secret}]":                          "args hold an address that the check refuses, which does not belong there",
		"--parent":                                                       "args are not a list",
	} {
		if want == "" {
			check(hooked(args))
		} else {
			check(hooked(args), want)
		}
	}
	change := func(old, new string) string {
		t.Helper()
		if !strings.Contains(hooked(good), old) {
			t.Fatalf("no %q", old)
		}
		return strings.Replace(hooked(good), old, new, 1)
	}
	const repo, rev = "https://github.com/ouroboric-dev/gungnir", "rev: v0.2.0"
	check(change(repo, "ssh://git@github.com/Ouroboric-Dev/gungnir.git"))
	check(change(repo, "git@github.com:ouroboric-dev/gungnir.git"))
	check(change(repo, "https://github.com/other/gungnir"), "repo is https://github.com/other/gungnir, and not "+repo)
	check(change(repo, "https://a:secret@github.com/ouroboric-dev/gungnir"), "repo is an address that the check refuses, and not "+repo)
	check(change("repo: "+repo, "repo: ''"), "repo is an address that the check refuses, and not "+repo)
	check(change("repo: "+repo, "other: x"), "repo is an address that the check refuses, and not "+repo)
	check(change(rev, "rev: 'https://a:secret@h/x'"), "rev an address that the check refuses is no release tag, such as v0.2.0")
	check(change("    args", "    'a:secret@h': 1\n    args"), "holds an address that the check refuses, and only id and args belong there")
	check(change(repo+"\n  "+rev, "local"), "repo is local, and not "+repo, "has no rev")
	for _, bad := range []string{"main", "v0.2", "v0.2.0-rc1", "v00.2.0", "0.2.0", strings.Repeat("a", 40), "V0.2.0", "v0.2.0 ''"} {
		check(change(rev, "rev: \""+bad+"\""), `rev "`+bad+`" is no release tag, such as v0.2.0`)
	}
	check(change(rev, "rev: 5"), "rev 5 is no release tag, such as v0.2.0")
	const id = "  - id: check-layers\n"
	check(change(id, id+"    entry: \"true\"\n"), "holds entry, and only id and args belong there")
	check(change(id, id+"    stages: [manual]\n    alias: x\n    files: ^$\n"), "holds alias, files, stages, and only id and args belong there")
	check(change(id, id+"    args: [--parent, org/top]\n"+id), "is there twice")
	check(change(id, id+id+id), "is there 3 times")
	check(hooked(good)+"- repo: local\n  hooks: [{id: check-layers, name: x, entry: 'true', language: system}]\n", "is there twice")
	check(change("rev: v0.2.0", "rev: main")+"    stages: [manual]\n", `rev "main" is no release tag, such as v0.2.0`, "holds stages, and only id and args belong there")

	// An alias is what it stands for, as pre-commit reads it.
	check("mine: &a [--parent, org/top]\n" + change("args: "+good, "args: *a"))
	check("mine: &a [--parent, org/x]\n"+change("args: "+good, "args: *a"), "args hold --parent org/x, and not --parent org/top")
}

func TestAHookUnderAnotherLayer(t *testing.T) {
	// A hook that agrees with the repository's own parent is right as soon as the link is, and the link is a problem already.
	const link = "mid:" + up + ": its hierarchy.yaml names " + hub + "other; top lists it"
	for args, want := range map[string]string{
		"[--parent, org/other]":     "",
		"[--parent, ORG/other.git]": "",
		"[--parent, org/third]":     "args hold --parent org/third, and not --parent org/top",
		"[]":                        "args do not hold --parent org/top",
	} {
		s := hookOf(t, hooked(args))
		s.repos[hub+"mid"][up] = parent(hub + "other")
		all := []string{link}
		if want != "" {
			all = append(all, "mid:.pre-commit-config.yaml: check-layers: "+want)
		}
		if got := noted(resolved(t, s.below("top")).Problems); !slices.Equal(got, all) {
			t.Errorf("%s: %q", args, got)
		}
	}
	// The name to write has no .git.
	s := hookOf(t, hooked("[]"))
	s.repos[hub+"mid"][up] = parent(hub + "top.git")
	o := s.below("top")
	gitIn(t, filepath.Join(o.Dir, ".git"), nil, "remote", "set-url", "origin", hub+"top.git")
	expect(t, resolved(t, o).Problems, "args do not hold --parent org/top")
	if got := noted(resolved(t, o).Problems); !strings.HasSuffix(got[0], " org/top") {
		t.Errorf("%q", got)
	}
}

func TestTheHookUnderAnotherHost(t *testing.T) {
	// --parent names a repository of github.com alone, so under any other layer it can only be wrong.
	for args, want := range map[string]string{
		"[]":                       "",
		"[--children]":             "",
		"[--parent, org/top]":      "args hold --parent org/top, and top is not on github.com",
		"[--parent=x, --parent=y]": "args hold --parent twice",
	} {
		s := &tree{t: t, repos: map[string]map[string]string{
			"https://git.example/org/top": {},
			"https://git.example/org/mid": {up: parent("https://git.example/org/top"), lintConfig: hooked(args)},
		}}
		o := options(s, checkout(t, "https://git.example/org/top", texts{up: parent("", "https://git.example/org/mid")}))
		o.Children = true
		var all []string
		if want != "" {
			all = []string{"check-layers: " + want}
		}
		expect(t, resolved(t, o).Problems, all...)
	}
}

func TestAnOldHookOfAChild(t *testing.T) {
	at := func(rev string) string { return strings.Replace(hooked("[--parent, org/top]"), "v0.2.0", rev, 1) }
	for _, c := range []struct{ child, own, want string }{
		{"v0.2.0", at("v0.2.0"), ""},
		{"v0.3.0", at("v0.2.0"), ""},
		{"v0.2.0", at("v0.2.1"), "v0.2.0 is older than v0.2.1"},
		{"v0.9.0", at("v0.10.0"), "v0.9.0 is older than v0.10.0"},
		{"v1.0.0", at("v0.10.0"), ""},
		{"v0.9.99999999999999999999", at("v1.0.0"), "v0.9.99999999999999999999 is older than v1.0.0"},
		{"v0.0.99999999999999999999", at("v0.0.100000000000000000000"), "v0.0.99999999999999999999 is older than v0.0.100000000000000000000"},
		// One that is no release is a problem already, and is not compared.
		{"main", at("v0.3.0"), "-"},
		// With no release in the checked repository's own entry there is nothing to compare with.
		{"v0.2.0", at("main"), ""},
		{"v0.2.0", "no file", ""},
		{"v0.2.0", "repos: [", ""},
		{"v0.2.0", strings.Replace(at("v0.3.0"), "ouroboric-dev", "other", 1), ""},
	} {
		s := hookOf(t, at(c.child))
		s.repos[hub+"top"][lintConfig] = c.own
		o := s.below("top")
		if c.own == "no file" {
			if err := os.Remove(filepath.Join(o.Dir, lintConfig)); err != nil {
				t.Fatal(err)
			}
		}
		var want []string
		if c.want == "-" {
			want = []string{`mid:.pre-commit-config.yaml: check-layers: rev "main" is no release tag, such as v0.2.0`}
		} else if c.want != "" {
			want = []string{"mid:.pre-commit-config.yaml: warning: check-layers: rev " + c.want + ", the rev of top"}
		}
		if got := noted(resolved(t, o).Problems); !slices.Equal(got, want) {
			t.Errorf("%s under %.60q: %q", c.child, c.own, got)
		}
	}
}

func TestAnOldHookFurtherDown(t *testing.T) {
	// The release is that of the checked repository, not that of the layer between.
	at := func(rev, above string) string {
		return strings.Replace(hooked("[--parent, org/"+above+"]"), "v0.2.0", rev, 1)
	}
	for mid, want := range map[string][]string{
		"v0.4.0": {"leaf:.pre-commit-config.yaml: warning: check-layers: rev v0.2.0 is older than v0.3.0, the rev of top"},
		"v0.1.0": {"mid:.pre-commit-config.yaml: warning: check-layers: rev v0.1.0 is older than v0.3.0, the rev of top",
			"leaf:.pre-commit-config.yaml: warning: check-layers: rev v0.2.0 is older than v0.3.0, the rev of top"},
	} {
		s := &tree{t: t, repos: map[string]map[string]string{
			hub + "top":  {up: parent("", hub+"mid"), lintConfig: at("v0.3.0", "x")},
			hub + "mid":  {up: parent(hub+"top", hub+"leaf"), lintConfig: at(mid, "top")},
			hub + "leaf": {up: parent(hub + "mid"), lintConfig: at("v0.2.0", "mid")},
		}}
		if got := noted(resolved(t, s.below("top")).Problems); !slices.Equal(got, want) {
			t.Errorf("%s: %q", mid, got)
		}
	}
}

func TestALintConfigThatHidesTheHook(t *testing.T) {
	good := hooked("[--parent, org/top]")
	for config, want := range map[string]string{
		good + "repos: []\n":             "does not parse: line ",
		good + "---\nrepos: []\n":        "does not parse: holds more than one YAML document",
		"---\n---\n" + good:              "does not parse: ",
		"repos: [\n":                     "does not parse: ",
		"[]\n":                           "no check-layers hook",
		"repos: {hooks: []}\n":           "no check-layers hook",
		"repos: [5, {hooks: [5, {}]}]\n": "no check-layers hook",
		strings.Replace(good, "  - id: check-layers\n    args", "  - <<: {id: check-layers}\n    args", 1):                  "does not parse: line ",
		"x: &h {id: check-layers, args: [--parent, org/top]}\n" + good[:strings.LastIndex(good, "  - id")] + "  - <<: *h\n": "does not parse: line ",
		// Go's reader takes these for a part of another hook, and pre-commit's for a part of this one.
		good + "\ufeff    stages: [manual]\n":                                  "does not parse: a byte order mark inside the text",
		good + "\ufeff  hooks: []\n":                                           "does not parse: a byte order mark inside the text",
		strings.Replace(good, "id: check-layers", "id: !!str check-layers", 1): "does not parse: line ",
	} {
		expect(t, resolved(t, hookOf(t, config).below("top")).Problems, "mid:.pre-commit-config.yaml: "+want)
	}
}

func TestAHookThatIsLong(t *testing.T) {
	long := strings.Repeat("x", 5000)
	many := "[--parent, org/top" + strings.Repeat(", "+long, 100) + "]"
	for _, config := range []string{
		"? " + long + "\n: 1\n? " + long + "\n: 1\n",
		hooked("[--parent, org/" + long + "]"),
		hooked(many),
		strings.Replace(hooked("[--parent, org/top]"), "v0.2.0", "v0.2."+strings.Repeat("9", 5000), 1),
		strings.Replace(hooked("[--parent, org/top]"), "ouroboric-dev", long, 1),
		hooked("[--parent, org/top]") + "    ? " + long + "\n    : 1\n",
	} {
		got := noted(resolved(t, hookOf(t, config).below("top")).Problems)
		if len(got) != 1 || len(got[0]) > 1300 || !strings.Contains(got[0], "…") {
			t.Errorf("%d problems for %.40q: %.200q", len(got), config, got)
		}
	}
	// Of the text of YAML there is more than of a name.
	got := noted(resolved(t, hookOf(t, "? "+long+"\n: 1\n? "+long+"\n: 1\n").below("top")).Problems)
	if len(got[0]) < 1000 {
		t.Errorf("%q", got)
	}
	// What is kept of one counts for the limit of the tree: what is wrong, and the values of --parent.
	for _, config := range []string{hooked(many), hooked("[--parent, " + long + "]")} {
		o := Options{Now: noon("2026-12-24"), Children: true, Source: hookOf(t, config), Dir: checkout(t, hub+"top", texts{up: parent("", hub+"mid")})}
		c := newResolver(o)
		c.mostKept = 1000
		if _, err := c.run(t.Context(), o); err == nil || !strings.Contains(err.Error(), "is larger than") {
			t.Errorf("error %v", err)
		}
	}
}
