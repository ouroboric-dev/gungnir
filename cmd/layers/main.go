// Command layers checks a repository against the layers above it, and with --children every repository below it
// (docs/architecture.md, "Layers").
//
//	layers check [--children] [--parent <owner>/<repository>] [--repo <owner>/<repository>] [<dir>]
//
// It prints one line for each problem and each warning, one for each repository below that has none, and last the chain.
// Exit 0 with no problem, 1 with one, and 2 when it could not check all and found none, or on bad usage.
package main

import (
	"context"
	"errors"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/ouroboric-dev/gungnir/layers"
)

const usage = `usage: layers check [--children] [--parent <owner>/<repository>] [--repo <owner>/<repository>] [<dir>]

  --children  check every repository below too
  --parent    the repository on github.com that must be the parent
  --repo      the repository on github.com that is checked, in place of the one that origin names
  <dir>       a folder of the repository that is checked; the current one when it is not given
`

func main() { os.Exit(stoppable()) }

// stoppable ends the calls of git and removes the temporary folders on a signal too: each git has a session of its own,
// so none of these signals reaches it.
func stoppable() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP, syscall.SIGQUIT)
	defer stop()
	return run(ctx, os.Args[1:], layers.GitSource(), time.Now, os.Stdout, os.Stderr)
}

// run is the command. What a test sets, and no operator and no repository can, are its arguments.
func run(ctx context.Context, args []string, src layers.Source, now func() time.Time, stdout, stderr io.Writer) int {
	o, err := options(args)
	if err != nil {
		return refuse(stderr, err)
	}
	o.Source, o.Now = src, now()
	r, err := layers.Resolve(ctx, o)
	switch {
	case layers.IsUsage(err):
		return refuse(stderr, err)
	case r == nil && ctx.Err() != nil:
		err = errors.New("it was stopped before the check ended")
	}
	return layers.Print(stdout, stderr, "layers", r, err)
}

func refuse(stderr io.Writer, err error) int {
	code := layers.Print(io.Discard, stderr, "layers", nil, err)
	_, _ = io.WriteString(stderr, usage)
	return code
}

// options reads the arguments. No message repeats one, since it may hold anything.
func options(args []string) (layers.Options, error) {
	var o layers.Options
	if len(args) == 0 || args[0] != "check" {
		return o, errors.New("the first word is not check")
	}
	folder := false
	for args = args[1:]; len(args) > 0; args = args[1:] {
		name, value, joined := strings.Cut(args[0], "=")
		var to **string
		switch {
		case args[0] == "--children":
			if o.Children {
				return o, errors.New("--children is given twice")
			}
			o.Children = true
			continue
		case name == "--parent":
			to = &o.Parent
		case name == "--repo":
			to = &o.Repo
		case strings.HasPrefix(args[0], "-"):
			return o, errors.New("there is an option that it does not have")
		case folder:
			return o, errors.New("two folders are given")
		case args[0] == "":
			return o, errors.New("the folder is an empty text")
		default:
			o.Dir, folder = args[0], true
			continue
		}
		if *to != nil {
			return o, errors.New(name + " is given twice")
		}
		if !joined {
			if len(args) == 1 {
				return o, errors.New(name + " has no value")
			}
			args = args[1:]
			value = args[0]
		}
		*to = &value
	}
	return o, nil
}
