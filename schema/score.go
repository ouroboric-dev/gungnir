package schema

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/ouroboric-dev/gungnir"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// ParseSuite parses a hidden suite's tests/manifest.json. A manifest that fails the schema or Validate
// is an error, never an empty suite: a scenario nobody can read must not count as a pass (spec §4.6).
func ParseSuite(data []byte) (gungnir.Suite, error) {
	var s gungnir.Suite
	if err := parseJSON("manifest", "suite.schema.json", data, &s); err != nil {
		return gungnir.Suite{}, err
	}
	if err := s.Validate(); err != nil {
		return gungnir.Suite{}, fmt.Errorf("manifest: %w", err)
	}
	return s, nil
}

// ParseScore parses a run's score.json, and refuses one whose tallies, categories, weights or reward do
// not add up.
func ParseScore(data []byte) (gungnir.Score, error) {
	var s gungnir.Score
	if err := parseJSON("score", "score.schema.json", data, &s); err != nil {
		return gungnir.Score{}, err
	}
	if err := s.Validate(); err != nil {
		return gungnir.Score{}, fmt.Errorf("score: %w", err)
	}
	return s, nil
}

// parseJSON validates one JSON document against the named schema, then decodes it into v without unknown fields and
// without a second document. v gets the value that the schema judged, never a second reading of the bytes; and a key
// that is repeated in one object is refused at any depth, since readers differ in which value counts.
func parseJSON(what, schemaName string, data []byte, v any) error {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := refuseRepeatedKeys(json.NewDecoder(bytes.NewReader(data)), ""); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	if err := validate(what, schemaName, doc); err != nil {
		return err
	}
	judged, err := json.Marshal(doc) // numbers are json.Number, so they keep their digits
	if err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	dec := json.NewDecoder(bytes.NewReader(judged))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

// refuseRepeatedKeys reads the next value of dec and refuses a key that an object holds twice, with its JSON pointer
// and never a value. The document was decoded before, so its depth is within encoding/json's limit.
func refuseRepeatedKeys(dec *json.Decoder, at string) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	open, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	for i := 0; dec.More(); i++ {
		next := fmt.Sprintf("%s/%d", at, i)
		if open == '{' {
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			key, _ := tok.(string) // the decoder gives no other token as a key
			next = at + "/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(key)
			if seen[key] {
				return fmt.Errorf("%s: a repeated key", next)
			}
			seen[key] = true
		}
		if err := refuseRepeatedKeys(dec, next); err != nil {
			return err
		}
	}
	_, err = dec.Token() // the closing bracket
	return err
}
