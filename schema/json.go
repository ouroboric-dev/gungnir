package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// readJSON reads data as exactly one JSON document, as the schemas judge it. A key that one object holds twice is
// refused at any depth, with a *repeatedKeyError, since readers differ in which of its values counts. That holds for a
// document that is only validated too: its caller decodes it with a reader of its own.
func readJSON(data []byte) (any, error) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // a number is for the schema to judge, also one that no float64 holds
	if err := refuseRepeatedKeys(dec, ""); err != nil {
		return nil, err
	}
	return doc, nil
}

// decodeJudged decodes into v the document that a schema judged, never a second reading of its bytes, and refuses a
// field that v does not have. The numbers of doc are json.Number, so each keeps its digits.
func decodeJudged(doc, v any) error {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return err
	}
	dec := json.NewDecoder(&b)
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// documentErrors is what a ValidationError lists of an error of readJSON.
func documentErrors(err error) []string {
	var repeated *repeatedKeyError
	if errors.As(err, &repeated) {
		return []string{repeated.Error()}
	}
	return []string{"(document) is not one JSON document: " + err.Error()}
}

// repeatedKeyError is a key that an object holds twice. It never holds a value.
type repeatedKeyError struct{ at, key string } // the JSON pointer of the member, and its key

func (e *repeatedKeyError) Error() string {
	return fmt.Sprintf("%s: key %s appears twice in one object", e.at, e.key)
}

// refuseRepeatedKeys reads the next value of dec, which is at the JSON pointer at, and refuses a key that an object
// holds twice. The document was decoded before, so its depth is within encoding/json's limit.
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
				return &repeatedKeyError{next, key}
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
