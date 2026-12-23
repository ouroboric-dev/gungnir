package gungnir

import (
	"bufio"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const (
	yggWord      = "yg" + "g "
	selfTestFile = "old_command_names_" + "test.go"
)

var oldYggCommand = regexp.MustCompile(`\b` + yggWord + `(retry|score|deps bump|metrics|status|review)\b`)

// newYggCommand maps the old command text to the new one.
var newYggCommand = map[string]string{
	yggWord + "retry":     yggWord + "run retry",
	yggWord + "score":     yggWord + "run score",
	yggWord + "review":    yggWord + "run review",
	yggWord + "metrics":   yggWord + "view metrics",
	yggWord + "status":    yggWord + "view status",
	yggWord + "deps bump": yggWord + "project deps bump",
}

// oldYggCommandNames returns the old command names in a line.
func oldYggCommandNames(line string) []string {
	return oldYggCommand.FindAllString(line, -1)
}

func TestOldYggCommandNamesInALine(t *testing.T) {
	for _, tc := range []struct {
		line string
		want []string
	}{
		{"(" + yggWord + "retry)", []string{yggWord + "retry"}},
		{"// " + yggWord + "deps bump ran", []string{yggWord + "deps bump"}},
		{yggWord + "run retry", nil},
		{yggWord + "run score", nil},
		{yggWord + "run review", nil},
		{yggWord + "view metrics", nil},
		{yggWord + "view status", nil},
		{yggWord + "project deps bump", nil},
		{yggWord + "models status", nil},
		{"when " + yggWord + "run runs", nil},
	} {
		got := oldYggCommandNames(tc.line)
		if fmt.Sprint(got) != fmt.Sprint(tc.want) {
			t.Errorf("%q: got %v, want %v", tc.line, got, tc.want)
		}
	}
}

// The old command names of ygg were removed; no file of this leaf may name them.
func TestNoOldYggCommandNames(t *testing.T) {
	root, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	err = filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(path)
		if d.IsDir() {
			if slash == ".git" || slash == ".impeccable/records" || d.Name() == "plans" {
				return fs.SkipDir
			}
			return nil
		}
		if slash == selfTestFile || !d.Type().IsRegular() {
			return nil
		}
		f, err := root.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
		for n := 1; sc.Scan(); n++ {
			for _, old := range oldYggCommandNames(sc.Text()) {
				t.Errorf("%s:%d: old command name %q; use %q", slash, n, old, strings.TrimSpace(newYggCommand[old]))
			}
		}
		return sc.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}
