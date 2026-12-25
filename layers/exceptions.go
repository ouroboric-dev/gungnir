package layers

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/ouroboric-dev/gungnir/schema"
)

var (
	exceptionID     = regexp.MustCompile(`^EX-[0-9]{4}-[0-9]{3}$`)
	exceptionFields = []string{"id", "rule", "scope", "what", "why", "approved_by", "date", "expires"}
	textFields      = []string{"what", "why", "approved_by"} // for a person to read
)

// below finds names among the repositories below the layer at a place of the chain. unread names each repository there
// that could not be read, so that a name below it may be missing from found. twice holds the two addresses of a name that two
// repositories have, where all of them were looked at.
type below func(holder int, names []string) (found map[string]bool, twice map[string]string, unread few)

// checkExceptions checks the exceptions of each level. checked is the place in the chain of the repository that is
// checked: a level below it is there because a layer checks what stands under it. An exception that has expired is an
// error for the repository that holds it, and a warning for a repository in its scope and for a layer above the holder.
// rules are those of checkRules for the same chain. The error is a name of a scope that could not be looked for.
func checkExceptions(chain []Level, rules map[string]Rule, checked int, below below, now time.Time) ([]Problem, error) {
	var problems []Problem
	var unsure []error
	const path = standards + "/" + exceptions
	today := now.UTC().Format(time.DateOnly)
	seen := map[string]bool{} // the IDs
	for place, level := range chain {
		say := func(message string) {
			problems = append(problems, Problem{Level: level.Name, Where: path, Message: message})
		}
		text, ok := level.Files[path]
		if !ok {
			continue
		}
		data, err := schema.DecodeStrictYAML(path, text)
		if err != nil {
			say("does not parse: " + strings.TrimPrefix(err.Error(), path+": "))
			continue
		}
		if data == nil { // an empty file holds nothing
			continue
		}
		records, ok := data.([]any)
		if !ok {
			say("is not a list of exceptions")
			continue
		}
		written, err := daysAsWritten(text)
		if err != nil {
			say("does not parse: " + err.Error())
			continue
		}

		var wanted []string
		for _, r := range records {
			names, _ := scopeOf(r)
			wanted = append(wanted, names...)
		}
		wanted = slices.DeleteFunc(wanted, func(name string) bool { return name == "*" })
		slices.Sort(wanted)
		wanted = slices.Compact(wanted)
		var found map[string]bool
		var twice map[string]string
		var unread few
		if len(wanted) > 0 {
			found, twice, unread = below(place, wanted)
		}

		doubts := 0
		for n, r := range records {
			name := fmt.Sprintf("#%d", n+1)
			record, ok := r.(map[string]any)
			if !ok {
				say(name + ": is not a mapping")
				continue
			}
			id, isText := record["id"].(string)
			if id != "" {
				name = id
			}
			add := func(format string, args ...any) { say(name + ": " + fmt.Sprintf(format, args...)) }
			for _, f := range exceptionFields {
				if text, isText := record[f].(string); record[f] != nil && slices.Contains(textFields, f) {
					if !isText {
						add("%s is not text", f)
					} else if !strings.ContainsFunc(text, shows) {
						add("%s says nothing", f)
					}
				} else if isMissing(record[f]) {
					add("missing field %s", f)
				}
			}
			for _, f := range sortedKeys(record) {
				if !slices.Contains(exceptionFields, f) {
					add("unknown field %s", f)
				}
			}
			if !isMissing(record["id"]) {
				if !isText || !exceptionID.MatchString(id) {
					add("the ID is not EX-YYYY-NNN")
				}
				if isText && seen[id] {
					add("duplicate exception ID")
				}
				seen[id] = true
			}
			if rule := record["rule"]; !isMissing(rule) {
				id, isText := rule.(string)
				if !isText {
					id = jsonText(rule)
				}
				if r, ok := rules[id]; !isText || !ok || r.place != place {
					add("rule %s is not a rule of %s", id, level.Name)
				}
			}
			names, wrong := scopeOf(r)
			if wrong != "" {
				add("%s", wrong)
			}
			var missing few
			for _, x := range names {
				switch {
				case twice[x] != "":
					add("scope %s names two repositories below %s, %s", x, level.Name, twice[x])
				case x == "*" || found[x]:
				case unread.count > 0:
					missing.add(cut(x))
				default:
					add("scope %s is not a repo below %s", x, level.Name)
				}
			}
			if missing.count > 0 {
				if doubts++; doubts <= 10 {
					was := "was"
					if missing.count > 1 {
						was = "were"
					}
					unsure = append(unsure, errors.New(onOneLine(fmt.Sprintf("%s: %s: cannot check the scope: %s %s not found, and these repositories below %s could not be read: %s",
						level.Name, cut(name), missing, was, level.Name, unread))))
				}
			}
			days := map[string]string{}
			for _, f := range []string{"date", "expires"} {
				if isMissing(record[f]) {
					continue
				}
				if _, err := time.Parse(time.DateOnly, written[n][f]); err != nil {
					add("%s is not YYYY-MM-DD", f)
				} else {
					days[f] = written[n][f]
				}
			}
			start, end := days["date"], days["expires"] // days in this form stand in the order of their text
			switch {
			case end == "":
			case end < start:
				add("expires before its date")
			case end < today: // expires is the last day that it covers
				covers := slices.Contains(names, "*") || slices.Contains(names, chain[checked].repository())
				if place >= checked || covers {
					add("expired after %s", end)
					problems[len(problems)-1].Warning = place != checked
				}
			}
		}
		if doubts > 10 {
			unsure = append(unsure, fmt.Errorf("%s: the scopes of %d more exceptions could not be checked", onOneLine(level.Name), doubts-10))
		}
	}
	return problems, errors.Join(unsure...)
}

// shows reports whether a reader sees the character: no space, and none that takes no room of its own.
func shows(r rune) bool {
	return unicode.IsPrint(r) && r != ' ' && !unicode.In(r, unicode.Mn, unicode.Other_Default_Ignorable_Code_Point)
}

func isMissing(v any) bool {
	list, isList := v.([]any)
	return v == nil || v == "" || isList && len(list) == 0
}

// scopeOf returns the names in the scope of a record, or what is wrong with it.
func scopeOf(record any) (names []string, wrong string) {
	fields, _ := record.(map[string]any)
	scope := fields["scope"]
	if isMissing(scope) {
		return nil, ""
	}
	const noNames = "scope is not a list of repo names"
	list, ok := scope.([]any)
	if !ok {
		return nil, noNames
	}
	for _, e := range list {
		name, ok := e.(string)
		if !ok {
			return nil, noNames
		}
		names = append(names, name)
	}
	if len(names) > 1 && slices.Contains(names, "*") {
		return nil, "scope mixes * with names"
	}
	return names, ""
}

// daysAsWritten reads the date and the expires of each record as text. The strict reader, which has passed the file,
// turns a day without quotes into a moment, so that a day and a time at midnight look the same.
func daysAsWritten(text []byte) ([]map[string]string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(text, &doc); err != nil {
		return nil, err
	}
	records := doc.Content[0].Content
	days := make([]map[string]string, len(records))
	for n, r := range records {
		days[n] = map[string]string{}
		for i := 0; i+1 < len(r.Content); i += 2 {
			if key := r.Content[i].Value; key == "date" || key == "expires" {
				days[n][key] = r.Content[i+1].Value
			}
		}
	}
	return days, nil
}
