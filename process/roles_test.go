package process

import (
	"os"
	"path/filepath"
	"testing"
)

// The graph of testdata/roles has every way that a session comes into a flat graph: inline nodes, a step, a loop and
// its reviewers, a foreach, a fanout, included graphs with and without an id and two deep, and a role that a parameter
// gives. No graph there says which agent or model a role has. The flat graph and its hash were made at dc3f603, before a
// graph could say so: they never change, since a run compares the hash with the one that it kept.
func TestAGraphWithoutRolesIsUnchanged(t *testing.T) {
	const hash = "7dd47c7fb6c2da0469bcec264e4071f9dbf6d58c3d9ace42392fc03d89bc6693"
	dir := filepath.Join("testdata", "roles")
	libs := map[string]Library{}
	for _, name := range []string{"jormungandr", "voluspa"} {
		libs[name] = Library{Name: name, FS: os.DirFS(filepath.Join(dir, name)), Commit: commitOf(name)}
	}
	res := mustResolve(t, Request{Graph: "voluspa/product", Libraries: libs})
	want, err := os.ReadFile(filepath.Join(dir, "product.flat.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if string(res.FlatYAML) != string(want) {
		t.Errorf("the flat graph changed:\n%s\nwant:\n%s", res.FlatYAML, want)
	}
	if res.Record.FlatSHA256 != hash {
		t.Errorf("the hash of the flat graph is %s, want %s", res.Record.FlatSHA256, hash)
	}
}
