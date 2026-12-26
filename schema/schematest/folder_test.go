package schematest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The options schema is made when a program starts, so what fails in it fails every test, in whichever folder a person stands. This test's
// own program is started again in folders whose names a URL would read in another way.
func TestTheOptionsSchemaStartsInAnyFolder(t *testing.T) {
	t.Parallel()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"plain", "Example Studio 100% real", "a b", "a#b", "a?b", "a b#c?d%"} {
		dir := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), self, "-test.run=^$")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("in a folder named %q: %v\n%.300s", name, err, out)
		}
	}
}
