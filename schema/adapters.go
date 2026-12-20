package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/santhosh-tekuri/jsonschema/v6/kind"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// Adapters is what the schema needs to know about the agent adapters. The schema asks and never names one:
// the registry of the agent package answers in a run, and schematest.Adapters in a test.
type Adapters interface {
	// Known reports whether name is an adapter.
	Known(name string) bool
	// Names lists the adapters in the order the registry holds them.
	Names() []string
	// Paid reports whether the role bills a paid API. An adapter that is not known is paid. PaysPerToken
	// passes the whole role; PaidModel, for a caller with only the agent and the model, passes only Agent and Model.
	Paid(role Role) bool
	// RunsLocal reports whether the adapter may name a local/<name> model.
	RunsLocal(name string) bool
	// SandboxOnly reports whether the adapter runs only in a sandbox.
	SandboxOnly(name string) bool
	// CheckOptions refuses a role whose options: block its adapter does not accept. The loader calls it for
	// every role, after its own checks, and prefixes the error with the file and the role.
	CheckOptions(role Role) error
}

// ValidateOptions holds role.Options to opts, the options schema of the role's adapter. A nil opts means the
// adapter takes none, so any key is an error. Every error is one short line that starts with "options:" (or
// names the adapter), without the role: the loader adds the file and the role.
func ValidateOptions(role Role, opts *jsonschema.Schema) error {
	if opts == nil {
		if len(role.Options) > 0 {
			keys := make([]string, 0, len(role.Options))
			for k := range role.Options {
				keys = append(keys, fmt.Sprintf("%q", k))
			}
			slices.Sort(keys)
			return fmt.Errorf("%s takes no options (got %s)", role.Agent, strings.Join(keys, ", "))
		}
		return nil
	}
	// A YAML int is an int, and the validator reads JSON numbers: a round trip makes the one the other.
	raw, err := json.Marshal(role.Options)
	if err != nil {
		return fmt.Errorf("options: %w", err)
	}
	if string(raw) == "null" {
		raw = []byte("{}")
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("options: %w", err)
	}
	err = opts.Validate(doc)
	if err == nil {
		return nil
	}
	var verr *jsonschema.ValidationError
	if !errors.As(err, &verr) {
		return fmt.Errorf("options: %w", err)
	}
	var lines []string
	collect(verr, &lines)
	return errors.New(strings.Join(lines, "; "))
}

// collect adds one line for each leaf of the validation error.
func collect(e *jsonschema.ValidationError, lines *[]string) {
	if len(e.Causes) > 0 {
		for _, c := range e.Causes {
			collect(c, lines)
		}
		return
	}
	where := strings.Join(e.InstanceLocation, ".")
	switch k := e.ErrorKind.(type) {
	case *kind.AdditionalProperties:
		for _, p := range k.Properties {
			*lines = append(*lines, fmt.Sprintf("options: unknown key %q", p))
		}
	case *kind.Required:
		for _, p := range k.Missing {
			*lines = append(*lines, "options: missing "+p)
		}
	case *kind.Type:
		*lines = append(*lines, fmt.Sprintf("options: %s must be %s", orOptions(where), typeWords(k.Want)))
	default:
		*lines = append(*lines, fmt.Sprintf("options: %s: %s", orOptions(where), e.ErrorKind.LocalizedString(optionsPrinter)))
	}
}

var optionsPrinter = message.NewPrinter(language.English)

func orOptions(where string) string {
	if where == "" {
		return "the block"
	}
	return where
}

// typeWords names a JSON type as a word: "a string", "an object".
func typeWords(want []string) string {
	names := make([]string, len(want))
	for i, w := range want {
		a := "a "
		if w != "" && strings.Contains("aeiou", w[:1]) {
			a = "an "
		}
		names[i] = a + w
	}
	return strings.Join(names, " or ")
}
