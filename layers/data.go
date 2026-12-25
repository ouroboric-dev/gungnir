package layers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/ouroboric-dev/gungnir/schema"
)

// higherIsStricter holds the numbers with a known stricter direction, each by its file relative to standards/ and its
// key. It is the only direction that there is. A new limit adds an entry here, in the pull request that adds the rule.
var higherIsStricter = map[[2]string]bool{{"hvergelmir/baseline.yaml", "images.min_age_days"}: true}

// Merged holds the data files of a chain, merged from the top down, by path relative to standards/.
type Merged map[string]*Value

// Value is one merged value: a mapping when Map is not nil, a list when List is not nil, and else a scalar.
type Value struct {
	Layer  string // the layer that set it first, or that set the stricter number
	Map    map[string]*Value
	List   []*Value
	Scalar any // a string, a json.Number, a bool or nil

	text string // the JSON form, which two equal values share
}

// checkData merges the data files of a chain and checks that each level only adds or tightens: a list holds every entry
// of the list above, a mapping merges key by key, a number moves only in its stricter direction, and any other scalar
// is equal.
func checkData(chain []Level) (Merged, []Problem) {
	var problems []Problem
	merged := Merged{}
	for _, level := range chain {
		for _, path := range level.Files.inStandards(yamlExtension) {
			rel := strings.TrimPrefix(path, standards+"/")
			if rel == exceptions {
				continue
			}
			data, err := schema.DecodeStrictYAML(path, level.Files[path])
			if err != nil {
				problems = append(problems, Problem{Level: level.Name, Where: path,
					Message: "does not parse: " + strings.TrimPrefix(err.Error(), path+": ")})
				continue
			}
			if data == nil { // an empty file holds nothing
				continue
			}
			below := own(data, level.Name, true)
			if merged[rel] == nil {
				merged[rel] = below
				continue
			}
			var found []string
			compare(rel, "", below, merged[rel], &found)
			for _, m := range found {
				problems = append(problems, Problem{Level: level.Name, Where: path, Message: m})
			}
			merged[rel] = merge(rel, "", below, merged[rel])
		}
	}
	return merged, problems
}

// compare compares a lower value with the merged value above it, and appends its messages to out.
func compare(rel, key string, below, above *Value, out *[]string) {
	say := func(format string, args ...any) {
		label := ""
		if key != "" {
			label = key + ": "
		}
		*out = append(*out, label+fmt.Sprintf(format, args...))
	}
	switch {
	case below.kind() != above.kind():
		say("is a %s, not a %s like the one in %s", below.kind(), above.kind(), above.Layer)
	case above.Map != nil:
		for _, k := range sortedKeys(below.Map) { // a key that is absent below is inherited
			if v, ok := above.Map[k]; ok {
				compare(rel, join(key, k), below.Map[k], v, out)
			}
		}
	case above.List != nil:
		has := below.entries()
		shown := map[string]string{} // the text of the entries by how they are shown
		for _, e := range below.List {
			shown[e.String()] = e.text
		}
		for _, e := range above.List {
			if has[e.text] {
				continue
			}
			if other, ok := shown[e.String()]; ok { // 14 and "14"
				say("drops %s from %s, and %s is another value", e.text, e.Layer, other)
			} else {
				say("drops %s from %s", e, e.Layer)
			}
		}
	case below.text == above.text:
	default:
		b, a := below.number(), above.number()
		switch {
		case b == nil || a == nil:
			from, to := above.String(), below.String()
			if from == to { // 14 and "14", or a day without quotes and with them
				from, to = above.text, below.text
			}
			say("%s differs from %s (%s)", to, from, above.Layer)
		case b.Cmp(a) == 0:
		case !higherIsStricter[[2]string{rel, key}]:
			say("no direction is known for this number (%s below %s in %s); add it to the directions in Gungnir, in the pull request that adds the rule",
				below, above, above.Layer)
		case b.Cmp(a) < 0:
			say("%s loosens %s (%s)", below, above, above.Layer)
		}
	}
}

// merge returns the merge of a lower value into the one above it. What compare refuses does not enter it: the value
// above stays.
func merge(rel, key string, below, above *Value) *Value {
	switch {
	case below.kind() != above.kind():
	case above.Map != nil:
		merged := &Value{Layer: above.Layer, Map: map[string]*Value{}}
		for k, v := range above.Map {
			merged.Map[k] = v
		}
		for k, v := range below.Map {
			if a, ok := above.Map[k]; ok {
				v = merge(rel, join(key, k), v, a)
			}
			merged.Map[k] = v
		}
		return merged
	case above.List != nil:
		merged := &Value{Layer: above.Layer, List: append([]*Value{}, above.List...)}
		has := above.entries()
		for _, e := range below.List {
			if !has[e.text] {
				has[e.text] = true
				merged.List = append(merged.List, e)
			}
		}
		return merged
	case higherIsStricter[[2]string{rel, key}]:
		if b, a := below.number(), above.number(); b != nil && a != nil && b.Cmp(a) > 0 {
			return below // the stricter number is the merged one, and this level set it
		}
	}
	return above
}

// own is a value of a file that one layer sets as a whole. compared says that a list in it is compared with another: only
// the entries of such a list need their text, and a list in a list is no such one.
func own(data any, layer string, compared bool) *Value {
	v := &Value{Layer: layer}
	switch data := data.(type) {
	case map[string]any:
		v.Map = map[string]*Value{}
		for k, e := range data {
			v.Map[k] = own(e, layer, compared)
		}
	case []any:
		v.List = []*Value{}
		for _, e := range data {
			entry := own(e, layer, false)
			if compared {
				entry.text = jsonText(e)
			}
			v.List = append(v.List, entry)
		}
	default:
		v.Scalar, v.text = data, jsonText(data)
	}
	return v
}

// jsonText is the one JSON form of a value: keys in order, and 14.0 as 14.
func jsonText(data any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(data); err != nil { // the strict reader returns only what JSON holds
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

func (v *Value) kind() string {
	switch {
	case v.Map != nil:
		return "mapping"
	case v.List != nil:
		return "list"
	}
	return "scalar"
}

func (v *Value) entries() map[string]bool {
	has := map[string]bool{}
	for _, e := range v.List {
		has[e.text] = true
	}
	return has
}

// number is the exact number of a scalar, or nil: true and "14" are none.
func (v *Value) number() *big.Rat {
	n, ok := v.Scalar.(json.Number)
	if !ok {
		return nil
	}
	r, ok := new(big.Rat).SetString(n.String())
	if !ok {
		return nil
	}
	return r
}

// midnight is what the strict reader makes of a day without quotes.
var midnight = regexp.MustCompile(`^([0-9]{4}-[0-9]{2}-[0-9]{2})T00:00:00Z$`)

// String is a scalar or a list's entry as the messages show it: a day as the day.
func (v *Value) String() string {
	if s, ok := v.Scalar.(string); ok {
		return midnight.ReplaceAllString(s, "$1")
	}
	return v.text
}

func join(key, k string) string {
	if key == "" {
		return k
	}
	return key + "." + k
}
