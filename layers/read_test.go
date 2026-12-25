package layers

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func write(t *testing.T, dir, path, text string) {
	t.Helper()
	at := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(at, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// problemsOf is what the three checks find.
func problemsOf(chain ...Level) []Problem {
	problems := checkOdd(chain)
	_, found := checkRules(chain)
	problems = append(problems, found...)
	_, found = checkData(chain)
	return append(problems, found...)
}

// notStrict are the inputs of TestStrictYAML in ../schema, which a test of another package cannot reach.
var notStrict = map[string]string{
	"a second document":                     "a: 1\n---\nb: 1\n",
	"an empty second document":              "a: 1\n---\n",
	"a second document that does not parse": "a: 1\n---\n[\n",
	"a key twice":                           "a: 1\nb: 1\na: 2\n",
	"a key twice, once in quotes":           "a: 1\n\"a\": 2\n",
	"a key twice, further down":             "a:\n  - b: 1\n    b: 2\n",
	"a number as a key":                     "1: a\n",
	"a word that is no string as a key":     "a: 1\ntrue: a\n",
	"a day as a key":                        "2026-12-25: a\n",
	"a list as a key":                       "? [a]\n: b\n",
	"a tag of its own":                      "a: !foo 1\n",
	"a tag of YAML":                         "a: !!str 1\n",
	"a tag with no name":                    "a: ! 1\n",
	"a tag with no name after a wide one":   "{é: 1, a: ! 1}\n",
	"a tag on a list":                       "a: ! [1]\n",
	"a tag on a mapping":                    "a: !\n  b: 1\n",
	"a tag on a key":                        "!!str a: 1\n",
	"a tag on nothing":                      "a: !!null\n",
	"an anchor":                             "a: &x 1\n",
	"an anchor on a key":                    "&x a: 1\n",
	"an alias":                              "a: &x 1\nb: *x\n",
	"an alias with no anchor":               "a: 1\nb: *x\n",
	"a merge key":                           "a: &x {b: 1}\nc:\n  <<: *x\n",
	"a merge key with no alias":             "<<: {b: 1}\n",
	"a merge key that hides a lower number": "x: &x {min_age_days: 7}\nimages: {<<: *x}\n",
	"no number":                             "a: .nan\n",
	"a number with no end":                  "a: [1, .inf]\n",
	"a negative one":                        "a: -.INF\n",
	"bytes that are not UTF-8":              "a: \"\xff\"\n",
	"UTF-16":                                "\xff\xfea\x00:\x00 \x001\x00",
	"1 MiB and a byte":                      "a: 1\n#" + strings.Repeat("x", 1<<20-5),
	"10,001 values":                         "[" + strings.Repeat("1,", 9999) + "1]",
	"text that does not parse":              "a: [\n",
}

func TestAFileThatCannotBeRead(t *testing.T) {
	top := level("top", map[string]string{baseline: "images: {min_age_days: 14}\n", "a.md": "## OU-AA-01 (MUST) x\n", "z.yaml": "a: 1\n"})
	for name, text := range notStrict {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "standards/"+baseline, text)
			write(t, dir, "standards/z.yaml", "a: 2\n")
			want := "does not parse: "
			if len(text) > 1<<20 {
				want = "cannot be read: larger than 1 MiB"
			}
			expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:standards/hvergelmir/baseline.yaml: "+want, "low:standards/z.yaml: a: no direction")
		})
	}
	t.Run("Markdown that is not UTF-8", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "standards/b.md", "# B \xff\xfe\n## OU-AA-01 (MUST) x\n")
		write(t, dir, "standards/c.md", "## OU-AA-01 (MUST) x\n")
		expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:standards/b.md: cannot be read: not UTF-8 (byte 4)", "low:standards/c.md:1: duplicate rule ID")
	})
	t.Run("Markdown of 1 MiB, and of a byte more", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, "standards/b.md", strings.Repeat("x", 1<<20))
		write(t, dir, "standards/c.md", strings.Repeat("x", 1<<20+1))
		low := readLevel(t, dir, "low")
		expect(t, problemsOf(top, low), "low:standards/c.md: cannot be read: larger than 1 MiB")
		if _, read := low.Files["standards/c.md"]; read || len(low.Files["standards/b.md"]) != 1<<20 {
			t.Error("the size was not asked first")
		}
	})
	// Opening a pipe would wait for ever, so it is not opened.
	for _, path := range []string{"standards/b.md", "standards/b.yaml", ".gitmodules", ".pre-commit-config.yaml", ".ygg/guardrails/hierarchy.yaml"} {
		t.Run("a pipe at "+path, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, "standards/c.md", "## OU-AA-01 (MUST) x\n")
			if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(filepath.Join(dir, path), 0o644); err != nil {
				t.Fatal(err)
			}
			expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:"+path+": cannot be read: not a regular file", "duplicate rule ID")
		})
	}
	for _, path := range []string{"standards/b.md", "standards/b.yaml", "standards/b", ".ygg", ".ygg/guardrails", ".gitmodules"} {
		t.Run("no permission at "+path, func(t *testing.T) {
			if os.Getuid() == 0 {
				t.Skip("root may open every file")
			}
			dir := t.TempDir()
			at := filepath.Join(dir, path)
			if folder := path == "standards/b" || strings.HasPrefix(path, ".ygg"); folder {
				write(t, at, "x.md", "")
			} else {
				write(t, dir, path, "")
			}
			if err := os.Chmod(at, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(at, 0o755) })
			expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:"+path+": cannot be read: permission denied")
		})
	}
	if _, err := readTree(filepath.Join(t.TempDir(), "none"), "low"); err == nil {
		t.Error("a folder that is not there reads as a repository with no rules")
	}
}

// loosened is a repository with a baseline that loosens that of above.
func loosened(t *testing.T) string {
	dir := t.TempDir()
	write(t, dir, "standards/"+baseline, "images: {min_age_days: 7}\n")
	write(t, dir, ".ygg/guardrails/hierarchy.yaml", "version: 1\n")
	write(t, dir, ".gitmodules", "")
	write(t, dir, ".pre-commit-config.yaml", "repos: []\n")
	return dir
}

func above() Level {
	return level("top", map[string]string{baseline: "images: {min_age_days: 14}\n"})
}

func TestALinkIsNoFolder(t *testing.T) {
	expect(t, problemsOf(above(), readLevel(t, loosened(t), "low")), loosensInLow)
	for _, path := range []string{"standards", "standards/hvergelmir", "standards/" + baseline, ".ygg", ".ygg/guardrails", ".ygg/guardrails/hierarchy.yaml", ".gitmodules", ".pre-commit-config.yaml"} {
		t.Run("a link at "+path, func(t *testing.T) {
			dir, real := loosened(t), loosened(t)
			at := filepath.Join(dir, path)
			if err := os.RemoveAll(at); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(real, path), at); err != nil {
				t.Fatal(err)
			}
			want := []string{"low:" + path + ": is a symbolic link"}
			if !strings.HasPrefix(path, "standards") {
				want = append(want, loosensInLow)
			}
			expect(t, problemsOf(above(), readLevel(t, dir, "low")), want...)
		})
	}
	for _, path := range []string{"standards/deep/er/x.png", ".ygg/guardrails/deep/x"} {
		t.Run("a link to nothing at "+path, func(t *testing.T) {
			dir := loosened(t)
			write(t, dir, filepath.Dir(path)+"/y", "")
			if err := os.Symlink("nothing", filepath.Join(dir, path)); err != nil {
				t.Fatal(err)
			}
			expect(t, problemsOf(above(), readLevel(t, dir, "low")), "low:"+path+": is a symbolic link", loosensInLow)
		})
	}
	for _, path := range []string{"standards", "standards/urd", "standards/hvergelmir", ".ygg", ".ygg/guardrails"} {
		t.Run("a plain file at "+path, func(t *testing.T) {
			dir := loosened(t)
			if err := os.RemoveAll(filepath.Join(dir, path)); err != nil {
				t.Fatal(err)
			}
			write(t, dir, path, "x")
			want := []string{"low:" + path + ": is a file, where the check expects a folder"}
			if path != "standards" && path != "standards/hvergelmir" {
				want = append(want, loosensInLow)
			}
			expect(t, problemsOf(above(), readLevel(t, dir, "low")), want...)
		})
	}
	for _, path := range []string{"standards/" + baseline, "standards/urd/exceptions.yaml", ".gitmodules", ".pre-commit-config.yaml"} {
		t.Run("a folder at "+path, func(t *testing.T) {
			dir := loosened(t)
			if err := os.RemoveAll(filepath.Join(dir, path)); err != nil {
				t.Fatal(err)
			}
			write(t, dir, path+"/x", "")
			problems := problemsOf(above(), readLevel(t, dir, "low"))
			if len(problems) == 0 {
				t.Fatal("no problem")
			}
			expect(t, problems[:1], "low:"+path+": is a folder, where the check expects a file")
		})
	}
	t.Run("a link that nothing reads", func(t *testing.T) {
		dir := loosened(t)
		if err := os.Symlink("nothing", filepath.Join(dir, ".ygg/other")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink("nothing", filepath.Join(dir, "README.md")); err != nil {
			t.Fatal(err)
		}
		expect(t, problemsOf(above(), readLevel(t, dir, "low")), loosensInLow)
	})
	// A commit gives what stands below .ygg too; the judge leaves it out.
	expect(t, checkOdd([]Level{{Name: "low", Odd: []Odd{{Path: ".ygg/other", What: Link}, {Path: ".ygg/other", What: Submodule}}}}))
}

func TestASubmoduleInStandards(t *testing.T) {
	for _, c := range []struct {
		path    string
		problem bool // with the layer above
		alone   bool // with no layer above
	}{
		{"standards/vendored", false, false},
		{"standards/deep/vendored", false, false},
		{"standards", true, true},
		{"standards/urd", true, true},
		{"standards/hvergelmir", true, false},
		{"standards/" + baseline, true, false},
		{".ygg", true, true},
		{".ygg/guardrails", true, true},
		{".ygg/guardrails/x", true, true},
		{".gitmodules", true, true},
	} {
		// Checked out, it holds a .git. Not checked out, as after a plain clone, it is an empty folder.
		for _, out := range []bool{true, false} {
			t.Run(c.path+map[bool]string{true: " checked out", false: " not checked out"}[out], func(t *testing.T) {
				dir := t.TempDir()
				write(t, dir, "standards/a.md", "# A\n")
				at := filepath.Join(dir, c.path)
				if err := os.RemoveAll(at); err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(at, 0o755); err != nil {
					t.Fatal(err)
				}
				want := "low:" + c.path + ": is a"
				if out {
					write(t, at, ".git", "gitdir: x\n")
					write(t, at, "x.yaml", "a: [\n")
					write(t, at, "x.md", "## OU-AA-01 MUST\n")
					want += " submodule"
				}
				low := readLevel(t, dir, "low")
				for problem, chain := range map[*bool][]Level{&c.problem: {above(), low}, &c.alone: {low}} {
					// An empty folder deeper in .ygg/guardrails hides nothing that the check reads.
					if *problem && (out || c.path != ".ygg/guardrails/x") {
						expect(t, problemsOf(chain...), want)
					} else {
						expect(t, problemsOf(chain...))
					}
				}
			})
		}
	}
	// A layer in the middle counts as above, and one below does not.
	sub := Level{Name: "low", Odd: []Odd{{Path: "standards/x", What: Submodule}}}
	x := level("mid", map[string]string{"x/y.yaml": "a: 1\n"})
	expect(t, checkOdd([]Level{{Name: "top"}, x, sub}), "low:standards/x: is a submodule")
	expect(t, checkOdd([]Level{sub, x}))
}

// A name that the check does not read, and that a person would take for one that it reads.
func TestANearName(t *testing.T) {
	top := level("top", map[string]string{baseline: "images: {min_age_days: 14}\n", "Deep/Data.yaml": "a: 1\n"})
	for path, right := range map[string]string{
		"standards/hvergelmir/baseline.yml":  "standards/hvergelmir/baseline.yaml",
		"standards/hvergelmir/Baseline.yaml": "standards/hvergelmir/baseline.yaml",
		"standards/Hvergelmir/BASELINE.YML":  "standards/hvergelmir/baseline.yaml",
		"standards/deep/data.yaml":           "standards/Deep/Data.yaml",
		"standards/urd/Exceptions.yaml":      "standards/urd/exceptions.yaml",
		"standards/new.yml":                  "standards/new.yaml",
		"standards/new.YAML":                 "standards/new.yaml",
		"standards/a.MD":                     "standards/a.md",
		"standards/a.markdown":               "standards/a.md",
		"standards/deep/a.mdx":               "standards/deep/a.md",
		".ygg/guardrails/hierarchy.yml":      ".ygg/guardrails/hierarchy.yaml",
		".ygg/guardrails/Hierarchy.yaml":     ".ygg/guardrails/hierarchy.yaml",
		".ygg/Guardrails/hierarchy.yaml":     ".ygg/guardrails/hierarchy.yaml",
		".ygg/hierarchy.yaml":                ".ygg/guardrails/hierarchy.yaml",
		".ygg/Hierarchy.yml":                 ".ygg/guardrails/hierarchy.yaml",
		".GitModules":                        ".gitmodules",
		".pre-commit-config.yml":             ".pre-commit-config.yaml",
		".Pre-Commit-Config.yaml":            ".pre-commit-config.yaml",
	} {
		t.Run(path, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, path, "{}\n")
			expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:"+path+": the check does not read this name: write "+right)
		})
	}
	dir := t.TempDir()
	for _, path := range []string{"standards/Deep/Data.yaml", "standards/a.txt", "standards/yml", "standards/a.md.bak", ".ygg/factory.yaml", ".ygg/guardrails/other.yaml", ".ygg/x/hierarchy.yml"} {
		write(t, dir, path, "a: 1\n")
	}
	expect(t, problemsOf(top, readLevel(t, dir, "low")))
	for path, c := range map[string][2]string{"Standards/a.md": {"Standards", "standards"}, ".YGG/guardrails/hierarchy.yaml": {".YGG", ".ygg"}} {
		dir := t.TempDir()
		write(t, dir, path, "x\n")
		expect(t, problemsOf(top, readLevel(t, dir, "low")), "low:"+c[0]+": the check does not read this name: write "+c[1])
	}
	// Two layers may spell a name in two ways, and a third then has the choice.
	mid := level("mid", map[string]string{"deep/data.yaml": "a: 1\n"})
	expect(t, problemsOf(top, mid, level("low", map[string]string{"deep/data.yaml": "a: 1\n"})), "mid:standards/deep/data.yaml: the check does not read this name")
	// The top of a chain has no layer above it to compare with, but the baseline has a known name.
	expect(t, problemsOf(level("top", map[string]string{"hvergelmir/Baseline.yaml": "a: 1\n"})), "write standards/hvergelmir/baseline.yaml")
}
