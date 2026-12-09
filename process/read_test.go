package process

import (
	"io/fs"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
)

// resolveFS resolves voluspa/software with jormungandr's files changed by edit.
func resolveFS(edit func(j, v fstest.MapFS)) error {
	j, v := jormungandr.fs(), voluspa("software", software).fs()
	edit(j, v)
	_, err := Resolve(Request{Graph: "voluspa/software", Libraries: map[string]Library{
		"jormungandr": {Name: "jormungandr", FS: j, Commit: commitOf("jormungandr")},
		"voluspa":     {Name: "voluspa", FS: v, Commit: commitOf("voluspa")},
	}})
	return err
}

func TestALibraryPartMustBeRegularFilesWithinLimits(t *testing.T) {
	if err := resolveFS(func(j, v fstest.MapFS) {}); err != nil {
		t.Fatalf("the libraries as they are: %v", err)
	}
	link := &fstest.MapFile{Data: []byte("../quality/prompt.md"), Mode: fs.ModeSymlink | 0o777}
	big := func(n int) *fstest.MapFile { return &fstest.MapFile{Data: make([]byte, n), Mode: 0o644} }
	cases := []struct {
		name string
		edit func(j, v fstest.MapFS)
		want []string
	}{
		{"a missing library", func(j, v fstest.MapFS) {
			v["graphs/software/graph.yaml"].Data = []byte(strings.Replace(string(v["graphs/software/graph.yaml"].Data), "jormungandr/plan", "mimir/plan", 1))
		}, []string{"graph voluspa/software", "node plan", "mimir/plan", "library mimir"}},
		{"a missing part", func(j, v fstest.MapFS) {
			v["graphs/software/graph.yaml"].Data = []byte(strings.Replace(string(v["graphs/software/graph.yaml"].Data), "jormungandr/plan", "jormungandr/absent", 1))
		}, []string{"graph voluspa/software", "node plan", "jormungandr/absent", "no step"}},
		{"a missing manifest", func(j, v fstest.MapFS) {
			delete(j, "steps/plan/step.yaml")
		}, []string{"step jormungandr/plan", "step.yaml"}},
		{"a missing prompt", func(j, v fstest.MapFS) {
			delete(j, "steps/plan/prompt.md")
		}, []string{"step jormungandr/plan", "prompt.md", "not a file of"}},
		{"a missing prompt of an inline node", func(j, v fstest.MapFS) {
			delete(v, "graphs/software/prompts/spec.md")
		}, []string{"graph voluspa/software", "node spec", "prompts/spec.md", "not a file of"}},
		{"a reviewer's missing prompt", func(j, v fstest.MapFS) {
			delete(j, "steps/quality/prompt.md")
		}, []string{"step jormungandr/quality", "prompt.md"}},
		{"a prompt that is a link", func(j, v fstest.MapFS) {
			j["steps/plan/prompt.md"] = link
		}, []string{"step jormungandr/plan", "steps/plan/prompt.md", "symlink"}},
		{"a link beside the prompt", func(j, v fstest.MapFS) {
			j["steps/plan/extra/more.md"] = link
		}, []string{"step jormungandr/plan", "steps/plan/extra/more.md", "symlink"}},
		{"a part folder that is a link", func(j, v fstest.MapFS) {
			for p := range j {
				if strings.HasPrefix(p, "steps/plan/") {
					delete(j, p)
				}
			}
			j["steps/plan"] = &fstest.MapFile{Data: []byte("quality"), Mode: fs.ModeSymlink | 0o777}
		}, []string{"step jormungandr/plan", "steps/plan", "symlink"}},
		{"a file that is not regular", func(j, v fstest.MapFS) {
			j["steps/plan/pipe"] = &fstest.MapFile{Mode: fs.ModeNamedPipe | 0o644}
		}, []string{"step jormungandr/plan", "steps/plan/pipe", "not a regular file"}},
		{"a library manifest that is a link", func(j, v fstest.MapFS) {
			j["library.yaml"] = &fstest.MapFile{Data: []byte("other.yaml"), Mode: fs.ModeSymlink | 0o777}
		}, []string{"library jormungandr", "library.yaml", "regular file"}},
		{"a library that names another", func(j, v fstest.MapFS) {
			j["library.yaml"].Data = []byte("name: mimir\nlevels: [steps, loops]\n")
		}, []string{"library jormungandr", "mimir"}},
		{"a part that names another", func(j, v fstest.MapFS) {
			j["steps/plan/step.yaml"].Data = []byte(strings.Replace(string(j["steps/plan/step.yaml"].Data), "name: plan", "name: planner", 1))
		}, []string{"step jormungandr/plan", "planner", "folder"}},
		{"a manifest above 1 MiB", func(j, v fstest.MapFS) {
			m := j["steps/plan/step.yaml"]
			m.Data = append(append([]byte{}, m.Data...), []byte("# "+strings.Repeat("x", MaxManifestBytes)+"\n")...)
		}, []string{"step jormungandr/plan", "step.yaml", "1048576 bytes"}},
		{"a library manifest above 1 MiB", func(j, v fstest.MapFS) {
			j["library.yaml"].Data = append([]byte("name: jormungandr\nlevels: [steps, loops]\n# "), make([]byte, MaxManifestBytes)...)
		}, []string{"library jormungandr", "library.yaml", "1048576 bytes"}},
		{"a part of more than 5000 files", func(j, v fstest.MapFS) {
			for i := 0; i <= MaxLibraryFiles; i++ {
				j["steps/plan/notes/n-"+strconv.Itoa(i)+".md"] = big(1)
			}
		}, []string{"step jormungandr/plan", "5000 files"}},
		{"a part of more than 64 MiB", func(j, v fstest.MapFS) {
			j["steps/plan/blob.bin"] = big(MaxLibraryBytes + 1)
		}, []string{"step jormungandr/plan", "67108864 bytes"}},
		{"a library whose parts add up to more than 64 MiB", func(j, v fstest.MapFS) {
			j["steps/plan/blob.bin"] = big(MaxLibraryBytes / 2)
			j["steps/quality/blob.bin"] = big(MaxLibraryBytes / 2)
		}, []string{"library jormungandr", "step jormungandr/quality", "67108864 bytes"}},
	}
	for _, c := range cases {
		wantErr(t, c.name, resolveFS(c.edit), c.want...)
	}
}
