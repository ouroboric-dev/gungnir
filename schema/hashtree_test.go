package schema

import (
	"os"
	"path/filepath"
	"testing"
)

// fixtureTree writes the fixture folder of TestHashTreeMatchesTheRealmHash.
func fixtureTree(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []struct {
		path, content string
		mode          os.FileMode
	}{
		{"prompt.md", "Plan the work.\n", 0o644},
		{"bin/run.sh", "#!/bin/sh\necho ok\n", 0o755},
		{"sub/deep/a.txt", "a", 0o644},
		{"sub/b.txt", "bb", 0o644},
		{"z.txt", "", 0o644},
	} {
		p := filepath.Join(dir, f.path)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(f.content), f.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// wantRealmHash is odin/internal/realm.Hash of the fixture folder above, made on 2026-12-09 by a throwaway test in
// that package (not committed) that wrote this same folder to a temporary folder outside any git work tree, so the
// plain-folder walk hashed it, and logged the result.
const wantRealmHash = "a38596dd66e9e2908854193d2469fb3774d7de5c035c9b4060f5afbc3a919248"

func TestHashTreeMatchesTheRealmHash(t *testing.T) {
	dir := fixtureTree(t)
	got, err := HashTree(os.DirFS(dir), ".")
	if err != nil {
		t.Fatal(err)
	}
	if got != wantRealmHash {
		t.Errorf("HashTree = %s, want the realm hash %s", got, wantRealmHash)
	}
	// A folder inside a larger tree hashes alike, with its paths relative to it.
	outer := t.TempDir()
	if err := os.Rename(dir, filepath.Join(outer, "part")); err != nil {
		t.Fatal(err)
	}
	if got, err := HashTree(os.DirFS(outer), "part"); err != nil || got != wantRealmHash {
		t.Errorf("HashTree of a sub folder = %s, %v", got, err)
	}
	// The execute bit and the content count.
	if err := os.Chmod(filepath.Join(outer, "part", "bin", "run.sh"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := HashTree(os.DirFS(outer), "part"); got == wantRealmHash {
		t.Error("a file that lost its execute bit should change the hash")
	}
}

func TestHashTreeRefusesWhatIsNotARegularFile(t *testing.T) {
	dir := fixtureTree(t)
	if err := os.Symlink("prompt.md", filepath.Join(dir, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := HashTree(os.DirFS(dir), "."); err == nil {
		t.Error("a symbolic link should be refused")
	}
	root := t.TempDir()
	if err := os.Symlink(dir, filepath.Join(root, "part")); err != nil {
		t.Skip(err)
	}
	if _, err := HashTree(os.DirFS(root), "part"); err == nil {
		t.Error("a folder that is a link should be refused")
	}
	if _, err := HashTree(os.DirFS(dir), "../x"); err == nil {
		t.Error("a path out of the tree should be refused")
	}
	if _, err := HashTree(os.DirFS(dir), "prompt.md"); err == nil {
		t.Error("a file is not a folder")
	}
}
