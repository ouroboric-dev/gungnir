package layers

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

const (
	hookID      = "check-layers"
	hookAddress = github + "/ouroboric-dev/gungnir"
)

var releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

// hook is the entry of check-layers in the lint config of a repository, as pre-commit reads it.
type hook struct {
	wrong   []string // what is wrong with it under any layer
	missing string   // what is missing, when there is none
	there   bool     // there is one, and its args are a list
	rev     string   // when it is a release of Gungnir
	parents []string // the values of --parent
}

// readHook reads the hook of a repository. One that is changed may pass in the repository's own lint and check nothing, so
// each difference from the one right form counts, and only what differs between repositories is left to checkHook.
func readHook(level Level) hook {
	text, ok := level.Files[lintConfig]
	if !ok {
		if slices.ContainsFunc(level.Odd, func(o Odd) bool { return o.Path == lintConfig }) {
			return hook{} // which is a problem already
		}
		return hook{missing: "no " + lintConfig + ", so no " + hookID + " hook"}
	}
	config, err := schema.DecodeLintConfig(lintConfig, text)
	if err != nil {
		return hook{wrong: []string{"does not parse: " + cutAt(strings.TrimPrefix(err.Error(), lintConfig+": "), 1000)}}
	}
	var entry, from map[string]any
	count := 0
	top, _ := config.(map[string]any)
	repos, _ := top["repos"].([]any)
	for _, r := range repos {
		repo, _ := r.(map[string]any)
		hooks, _ := repo["hooks"].([]any)
		for _, h := range hooks {
			if h, _ := h.(map[string]any); h["id"] == hookID {
				entry, from = h, repo
				count++
			}
		}
	}
	h := hook{}
	say := func(format string, args ...any) {
		h.wrong = append(h.wrong, hookID+": "+fmt.Sprintf(format, args...))
	}
	switch {
	case count == 0:
		return hook{missing: "no " + hookID + " hook"}
	case count == 2:
		say("is there twice")
		return h
	case count > 2:
		say("is there %d times", count)
		return h
	}
	what := otherRepo(from["repo"])
	if what != "" {
		say("repo is %s, and not %s", what, hookAddress)
	}
	if rev, ok := from["rev"]; !ok {
		say("has no rev")
	} else if text, _ := rev.(string); releaseTag.MatchString(text) && len(text) <= 100 {
		if what == "" {
			h.rev = text
		}
	} else {
		say("rev %s is no release tag, such as v0.2.0", quoted(rev))
	}
	var keys few
	for _, key := range sortedKeys(entry) {
		if key != "id" && key != "args" {
			keys.add(safely(key))
		}
	}
	if keys.count > 0 {
		say("holds %s, and only id and args belong there", keys)
	}
	args, ok := entry["args"].([]any)
	if _, given := entry["args"]; given && !ok {
		say("args are not a list")
		return h
	}
	h.there = true
	var others few
	children := 0
	for n := 0; n < len(args); n++ {
		text, _ := args[n].(string)
		value, joined := strings.CutPrefix(text, "--parent=")
		switch {
		case text == "--children":
			children++
		case joined:
			h.parents = append(h.parents, cutAt(value, 1000))
		case text == "--parent":
			value := ""
			if n++; n < len(args) {
				if value, ok = args[n].(string); !ok {
					value = fmt.Sprint(args[n])
				}
			}
			h.parents = append(h.parents, cutAt(value, 1000))
		default:
			others.add(quoted(args[n]))
		}
	}
	if len(h.parents) > 2 { // two are wrong already
		h.parents = h.parents[:2]
	}
	if children > 1 {
		say("args hold --children twice")
	}
	if others.count == 1 {
		say("args hold %s, which does not belong there", others)
	} else if others.count > 1 {
		say("args hold %s, which do not belong there", others)
	}
	return h
}

// otherRepo is what a message calls a repo that is not Gungnir's, and "" for Gungnir's.
func otherRepo(repo any) string {
	text, _ := repo.(string)
	if a, err := schema.ParseRemote(text, schema.Address{}); err == nil {
		if b, err := schema.ParseAddress(hookAddress); err == nil && same(a, b) {
			return ""
		}
	}
	return safely(text)
}

const hidden = "an address that the check refuses"

// safely is a text of a lint config in a message. One that could hold a password is not repeated.
func safely(text string) string {
	if _, err := schema.ParseRemote(text, schema.Address{}); err != nil && (text == "" || strings.ContainsAny(text, ":@")) {
		return hidden
	}
	return cut(text)
}

func quoted(value any) string {
	text, ok := value.(string)
	if !ok {
		return safely(fmt.Sprint(value))
	}
	if text != "" && safely(text) == hidden {
		return hidden
	}
	return `"` + cut(text) + `"`
}

// older reports whether a release tag comes before another. Its numbers may be longer than an int.
func older(a, b string) bool {
	as, bs := strings.Split(a[1:], "."), strings.Split(b[1:], ".")
	return slices.CompareFunc(as, bs, func(x, y string) int {
		return cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y))
	}) < 0
}

// checkHook checks the hook of a repository under a layer that lists it. own is that of the checked repository.
func checkHook(own, by, n *node) []Problem {
	var problems []Problem
	say := func(message string) {
		problems = append(problems, Problem{Level: n.level.Name, Where: lintConfig, Message: message})
	}
	for _, what := range n.hook.wrong {
		say(what)
	}
	if n.hook.rev != "" && own.hook.rev != "" && older(n.hook.rev, own.hook.rev) {
		say(fmt.Sprintf("%s: rev %s is older than %s, the rev of %s", hookID, n.hook.rev, own.hook.rev, own.level.Name))
		problems[len(problems)-1].Warning = true
	}
	_, _, _, path := split(by.level.Addr)
	name := strings.TrimSuffix(path, ".git")
	wanted := "--parent " + name
	onGithub := hostOf(by.level.Addr) == "github.com"
	if n.hook.missing != "" && onGithub {
		say(fmt.Sprintf("%s; add it with args: [--parent, %s]", n.hook.missing, name))
	} else if n.hook.missing != "" {
		say(n.hook.missing + "; add it with no args")
	}
	if !n.hook.there {
		return problems
	}
	names := func(a *schema.Address) bool { // --parent does, alone
		if a == nil || len(n.hook.parents) != 1 {
			return false
		}
		named, err := onServer("--parent", github, n.hook.parents[0])
		return err == nil && same(named, *a)
	}
	switch parents := n.hook.parents; {
	case len(parents) > 1:
		say(hookID + ": args hold --parent twice")
	case names(&by.level.Addr) || names(n.hierarchy.Parent): // when these are two, the link is a problem already
	case !onGithub && len(parents) == 1: // the option names a repository there, and no other
		say(fmt.Sprintf("%s: args hold %s, and %s is not on github.com", hookID, given(parents[0]), by.level.Name))
	case !onGithub:
	case len(parents) == 0:
		say(hookID + ": args do not hold " + wanted)
	default:
		say(fmt.Sprintf("%s: args hold %s, and not %s", hookID, given(parents[0]), wanted))
	}
	return problems
}

// given is what a message calls a --parent with a value.
func given(value string) string {
	if value == "" {
		return "--parent with no value"
	}
	if text := safely(value); text != hidden {
		return "--parent " + text
	}
	return "--parent with " + hidden
}
