package schema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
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
	if err := refuseRepeatedKeys(dec); err != nil {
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
type repeatedKeyError struct {
	key  string
	path []string // the way to the object: its keys and list indexes, the innermost first
}

// Error names the object by its JSON pointer, then the key. Both come from outside, so they are cut, and quoted unless
// they are plain.
func (e *repeatedKeyError) Error() string {
	const maxPointer, maxKey = 200, 64
	at := "(document)"
	if len(e.path) > 0 {
		var b strings.Builder
		for i := len(e.path) - 1; i >= 0 && b.Len() <= maxPointer; i-- {
			b.WriteString("/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(e.path[i]))
		}
		at = printable(b.String(), maxPointer)
	}
	return fmt.Sprintf("%s: key %s appears twice in one object", at, printable(e.key, maxKey))
}

var plainName = regexp.MustCompile(`^[A-Za-z0-9_.$/~-]+$`)

// printable returns a name from outside for a message: as it is when it is plain and at most limit bytes, else quoted
// and cut there.
func printable(name string, limit int) string {
	if len(name) > limit {
		return strconv.Quote(strings.ToValidUTF8(name[:limit], "")) + "…"
	}
	if plainName.MatchString(name) {
		return name
	}
	return strconv.Quote(name)
}

// refuseRepeatedKeys reads the next value of dec and refuses a key that an object holds twice. The document was decoded
// before, so its depth is within encoding/json's limit. The way to the object is put together only for the error, as the
// calls return: a pointer for each value would make a long key over a long list cost their product.
func refuseRepeatedKeys(dec *json.Decoder) error {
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
		var key string
		if open == '{' {
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			key, _ = tok.(string) // the decoder gives no other token as a key
			if seen[key] {
				return &repeatedKeyError{key: key}
			}
			seen[key] = true
		}
		if err := refuseRepeatedKeys(dec); err != nil {
			var repeated *repeatedKeyError
			if errors.As(err, &repeated) {
				if open == '[' {
					key = strconv.Itoa(i)
				}
				repeated.path = append(repeated.path, key)
			}
			return err
		}
	}
	_, err = dec.Token() // the closing bracket
	return err
}
