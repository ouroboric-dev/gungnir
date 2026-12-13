package starter

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"text/template"
)

// Suffix marks a template: the file X.tmpl renders to X.
const Suffix = ".tmpl"

// Render renders every template of templates with the model and returns each file by its path in the umbrella:
// the template's path without Suffix, slash-separated. The map holds no order; a caller that writes or prints the
// files sorts the paths, and a render of the same templates and model is byte-identical.
//
// Render checks the model first (Model.Check). It refuses a file of templates that is not a template (every file
// must end in Suffix; a plain file is copied by its realm, not rendered), a file that is not regular (a symlink), a
// template whose target path is empty or outside the umbrella, a template that does not parse or names a function
// other than the text/template built-ins and json, shell, makeEscape and upper, and a template that names a field the model lacks. It reads
// only templates.
func Render(templates fs.FS, m Model) (map[string][]byte, error) {
	if err := m.Check(); err != nil {
		return nil, err
	}
	out := map[string][]byte{}
	err := fs.WalkDir(templates, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		target := strings.TrimSuffix(p, Suffix)
		switch {
		case !insideUmbrella(p):
			return fmt.Errorf("starter: template %s would write %s, which is outside the umbrella", p, target)
		case !d.Type().IsRegular():
			return fmt.Errorf("starter: %s is not a regular file", p)
		case !strings.HasSuffix(p, Suffix):
			return fmt.Errorf("starter: %s is not a template: every file of the starter templates ends in %s", p, Suffix)
		case !insideUmbrella(target):
			return fmt.Errorf("starter: template %s names no file to write", p)
		}
		text, err := fs.ReadFile(templates, p)
		if err != nil {
			return err
		}
		t, err := template.New(p).Option("missingkey=error").Funcs(funcs()).Parse(string(text))
		if err != nil {
			return fmt.Errorf("starter: %w", err)
		}
		var buf bytes.Buffer
		if err := t.Execute(&buf, m); err != nil {
			return fmt.Errorf("starter: %w", err)
		}
		out[target] = buf.Bytes()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// funcs returns the functions a starter template may call, beside text/template's built-ins: a fresh map each call.
//
//   - json: a string, int, bool or list of strings or ints as JSON, with no HTML escaping. So written, it is valid
//     YAML too: a double-quoted scalar or a flow sequence.
//   - shell: a string as one POSIX shell word, in single quotes.
//   - makeEscape: a string with each $ doubled, as a Makefile recipe needs.
//   - upper: a string in upper case, such as a service name in a variable's name.
func funcs() template.FuncMap {
	return template.FuncMap{
		"json":       toJSON,
		"shell":      func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" },
		"makeEscape": func(s string) string { return strings.ReplaceAll(s, "$", "$$") },
		"upper":      strings.ToUpper,
	}
}

// toJSON writes a string, an int, a bool or a list of strings or ints as JSON, with ", " between the items of a
// list (as yamllint wants) and no HTML escaping. It refuses any other value, so a template cannot print a struct.
func toJSON(v any) (string, error) {
	switch v := v.(type) {
	case string:
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(v); err != nil {
			return "", err
		}
		return strings.TrimSuffix(buf.String(), "\n"), nil
	case int:
		return strconv.Itoa(v), nil
	case bool:
		return strconv.FormatBool(v), nil
	case []string:
		return jsonList(v)
	case []int:
		return jsonList(v)
	}
	return "", fmt.Errorf("json writes a string, an int, a bool or a list of strings or ints, not %T", v)
}

func jsonList[T string | int](list []T) (string, error) {
	items := make([]string, len(list))
	for i, x := range list {
		s, err := toJSON(x)
		if err != nil {
			return "", err
		}
		items[i] = s
	}
	return "[" + strings.Join(items, ", ") + "]", nil
}
