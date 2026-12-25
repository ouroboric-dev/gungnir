package layers

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/ouroboric-dev/gungnir/schema"
)

// Odd is a path where the check reads that is no regular file which it reads. A reader reports each one that it meets,
// and checkOdd alone judges them, so that a working tree and a commit cannot come to differ.
type Odd struct {
	Path   string
	What   What
	Reason string // why an Unreadable one could not be read
}

// What is found at an odd path.
type What int

const (
	Link        What = iota // a symbolic link, which no reader follows
	Submodule               // a submodule, or a folder that holds .git
	PlainFile               // a file that the check does not read; it may stand in the place of a folder
	Folder                  // a folder with the name of a file that the check reads
	EmptyFolder             // a folder with nothing in it, as a submodule that is not checked out leaves one
	Unreadable
)

func (o Odd) message() string {
	switch o.What {
	case Link:
		return "is a symbolic link, and the check follows none"
	case Submodule:
		return "is a submodule, where the check expects a file or a folder of this repository"
	case PlainFile:
		return "is a file, where the check expects a folder"
	case Folder:
		return "is a folder, where the check expects a file"
	case EmptyFolder:
		return "is an empty folder, as a submodule that is not checked out leaves one"
	}
	return "cannot be read: " + o.Reason
}

// checkOdd judges what each level holds in the place of a file or a folder, so that none of it reads as no rules, no
// data or no layer above.
func checkOdd(chain []Level) []Problem {
	var problems []Problem
	files := map[string]bool{schema.HierarchyFile: true, gitmodules: true, lintConfig: true, standards + "/" + exceptions: true}
	folders := map[string]bool{}
	expect := func(file string) {
		files[file] = true
		for i, c := range file {
			if c == '/' {
				folders[file[:i]] = true
			}
		}
	}
	for file := range files {
		expect(file)
	}
	for _, level := range chain {
		for _, o := range level.Odd {
			below := isBelow(o.Path, standards)
			place := below || files[o.Path] || folders[o.Path] || isBelow(o.Path, schema.GuardrailsFolder)
			switch o.What {
			case Submodule:
				place = place && !below || files[o.Path] || folders[o.Path] // another one below standards/ is left out
			case PlainFile:
				place = folders[o.Path]
			case Folder:
				place = files[o.Path]
			case EmptyFolder:
				place = files[o.Path] || folders[o.Path]
			}
			if place {
				problems = append(problems, Problem{Level: level.Name, Where: o.Path, Message: o.message()})
			}
		}
		for _, file := range level.Files.inStandards(yamlExtension) { // the levels below are held to it
			expect(file)
		}
	}
	return problems
}

// readTree reads a level from the working tree whose top is dir. It follows no link and opens nothing but regular files.
func readTree(dir, name string) (Level, error) {
	level := Level{Name: name, Files: Files{}}
	if info, err := os.Stat(dir); err != nil {
		return level, err
	} else if !info.IsDir() {
		return level, fmt.Errorf("%s: not a folder", dir)
	}
	for _, path := range []string{standards, filepath.Dir(schema.GuardrailsFolder), gitmodules, lintConfig} {
		level.visit(dir, path)
	}
	return level, nil
}

func (l *Level) visit(dir, path string) {
	at := filepath.Join(dir, path)
	unreadable := func(reason string) { l.Odd = append(l.Odd, Odd{path, Unreadable, reason}) }
	info, err := os.Lstat(at)
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		unreadable(reason(err))
	case info.Mode()&fs.ModeSymlink != 0:
		l.Odd = append(l.Odd, Odd{Path: path, What: Link})
	case info.IsDir():
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil {
			l.Odd = append(l.Odd, Odd{Path: path, What: Submodule})
			return
		}
		entries, err := os.ReadDir(at)
		switch {
		case err != nil:
			unreadable(reason(err))
			return
		case len(entries) == 0:
			l.Odd = append(l.Odd, Odd{Path: path, What: EmptyFolder})
			return
		case isRead(path):
			l.Odd = append(l.Odd, Odd{Path: path, What: Folder})
		}
		switch path {
		case gitmodules, lintConfig:
		case filepath.Dir(schema.GuardrailsFolder): // nothing else in .ygg is read
			l.visit(dir, schema.GuardrailsFolder)
		default:
			for _, e := range entries {
				l.visit(dir, path+"/"+e.Name())
			}
		}
	case !isRead(path):
		l.Odd = append(l.Odd, Odd{Path: path, What: PlainFile})
	case !info.Mode().IsRegular():
		unreadable("not a regular file") // to open a pipe would wait for ever
	default:
		data, err := os.ReadFile(at)
		if err != nil {
			unreadable(reason(err))
			return
		}
		l.Files[path] = data
	}
}

// reason is why a file could not be read, without its path on this machine.
func reason(err error) string {
	if e := (*fs.PathError)(nil); errors.As(err, &e) {
		return e.Err.Error()
	}
	return err.Error()
}
