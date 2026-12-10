// Package process resolves a graph of a process library into a flat schema-2 graph (spec §3.7): it reads the parts
// the graph uses through each library's fs.FS, expands its uses of steps and loops into nodes, binds their input
// names, and returns the flat graph, its bytes, the prompts it names and the parts it read.
package process

import (
	"bytes"
	"fmt"
	"io/fs"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir/schema"
	"go.yaml.in/yaml/v3"
)

// Library is a process library as a resolution reads it.
type Library struct {
	Name   string
	FS     fs.FS  // the library's tree: at Commit, or its working folder when Local
	Commit string // 40 hex; empty when Local
	Local  bool
}

// Request is what a resolution starts from.
type Request struct {
	Graph     string             // "<library>/<graph>"
	Libraries map[string]Library // by name
	Run       map[string]string  // --set, raw
	Factory   map[string]any     // factory.yaml params for this graph, as decoded
	Switches  []string           // jormungandr.Switches(): the engine switches a loop may name
}

// Resolved is a resolved graph.
type Resolved struct {
	Name, Version string // the top graph's
	DesignInput   bool
	Serves        []string
	Flat          *schema.Graph     // schema 2, parsed back by schema.ParseGraph
	FlatYAML      []byte            // what Odin writes as the process pack's graph.yaml
	Files         map[string][]byte // process pack path -> bytes: every prompt the flat graph names
	Record        schema.Process    // spec §3.8, without the skills hash and the fingerprint
}

// Resolve resolves the request's graph (spec §3.7): it reads every part through its library's FS, expands the uses
// of steps and loops into nodes, binds their input names, writes each prompt under parts/<library>/<level>/<part>/,
// encodes the flat graph, parses it back with schema.ParseGraph and checks its prompts. A refusal names the part and
// the rule; one of the flat graph names the part each node it names comes from. The same request gives the same
// bytes.
func Resolve(req Request) (*Resolved, error) {
	ref, err := schema.ParseRef(req.Graph)
	if err != nil {
		return nil, fmt.Errorf("the graph to run: %w", err)
	}
	x := newExpander(req)
	top, err := x.part(nil, ref, schema.LevelGraph)
	if err != nil {
		return nil, err
	}
	g := top.graph
	if len(g.Params) > 0 {
		return nil, fmt.Errorf("%s declares parameters (%s): a graph's parameters are not resolved yet", top, strings.Join(slices.Sorted(maps.Keys(g.Params)), ", "))
	}
	nodes, err := x.expand(top, g.Nodes, scope{}, "")
	if err != nil {
		return nil, err
	}
	flat := &schema.Graph{Name: g.Name, Version: g.Version, Schema: schema.GraphSchema, Nodes: nodes}
	data, err := encodeGraph(flat)
	if err != nil {
		return nil, fmt.Errorf("%s: the resolved graph cannot be written: %w", top, err)
	}
	parsed, err := schema.ParseGraph(flatFile, data)
	if err != nil {
		return nil, x.refused(top, err)
	}
	if err := parsed.CheckPromptFiles(x.files); err != nil {
		return nil, x.refused(top, err)
	}
	return &Resolved{
		Name: g.Name, Version: g.Version, DesignInput: g.DesignInput, Serves: slices.Clone(g.Serves),
		Flat: parsed, FlatYAML: data, Files: x.files,
		Record: schema.Process{Parts: x.recordParts()},
	}, nil
}

// flatFile is the name the flat graph has in the process pack, and in the refusals of ParseGraph.
const flatFile = "graph.yaml"

// namedNode finds the nodes a refusal of ParseGraph or CheckPrompts names: "node <id>", "loop <id>", or an id in
// double quotes (a session key, a reviews).
var namedNode = regexp.MustCompile(`\b(?:node|loop) ([a-z][a-z0-9-]*)|"([a-z][a-z0-9-]*)"`)

// refused returns a refusal of the flat graph with the source of each node it names.
func (x *expander) refused(top *part, err error) error {
	var from []string
	seen := map[string]bool{}
	for _, m := range namedNode.FindAllStringSubmatch(err.Error(), -1) {
		id := m[1] + m[2]
		if src, ok := x.sources[id]; ok && !seen[id] {
			seen[id] = true
			from = append(from, fmt.Sprintf("node %s comes from %s", id, src))
		}
	}
	if len(from) == 0 {
		return fmt.Errorf("%s, resolved: %w", top, err)
	}
	return fmt.Errorf("%s, resolved: %w (%s)", top, err, strings.Join(from, "; "))
}

// recordParts lists the parts the resolution read, for the process record: sorted by ref, then by level.
func (x *expander) recordParts() []schema.ProcessPart {
	out := make([]schema.ProcessPart, 0, len(x.parts))
	for _, p := range x.parts {
		commit := p.lib.Commit
		if p.lib.Local {
			commit = ""
		}
		out = append(out, schema.ProcessPart{Ref: p.ref.String(), Level: p.level, Version: p.version, Commit: commit, SHA256: p.sha256})
	}
	slices.SortFunc(out, func(a, b schema.ProcessPart) int {
		if c := strings.Compare(a.Ref, b.Ref); c != 0 {
			return c
		}
		return strings.Compare(string(a.Level), string(b.Level))
	})
	return out
}

// encodeGraph writes the flat graph as a graph.yaml of schema 2, with yaml.v3 at an indent of 2. A node writes the
// keys of schema.Node in their order, each that holds a value: an empty one is the key left out, which ParseGraph
// reads as before. A duration is written in one unit, as the schema asks, and a fanout's reviews as the number it is.
func encodeGraph(g *schema.Graph) ([]byte, error) {
	nodes := &yaml.Node{Kind: yaml.SequenceNode}
	for _, n := range g.Nodes {
		v, err := mapping(reflect.ValueOf(n), n.Kind)
		if err != nil {
			return nil, err
		}
		nodes.Content = append(nodes.Content, v)
	}
	doc := &yaml.Node{Kind: yaml.MappingNode}
	for _, kv := range []struct {
		key string
		val any
	}{{"name", g.Name}, {"version", g.Version}, {"schema", g.Schema}} {
		v := &yaml.Node{}
		if err := v.Encode(kv.val); err != nil {
			return nil, err
		}
		doc.Content = append(doc.Content, scalar(kv.key), v)
	}
	doc.Content = append(doc.Content, scalar("nodes"), nodes)
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func scalar(s string) *yaml.Node { return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s} }

// mapping writes a schema.Node or a schema.Reviewer, field by field, by their yaml keys. kind is the node's.
func mapping(v reflect.Value, kind schema.NodeKind) (*yaml.Node, error) {
	out := &yaml.Node{Kind: yaml.MappingNode}
	t := v.Type()
	for i := range t.NumField() {
		key, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		f := v.Field(i)
		if key == "" || key == "-" || f.IsZero() || (f.Kind() == reflect.Slice || f.Kind() == reflect.Map) && f.Len() == 0 {
			continue
		}
		val := &yaml.Node{}
		switch x := f.Interface().(type) {
		case schema.Duration:
			s, err := duration(x)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
			val = scalar(s)
		case []schema.Node:
			val.Kind = yaml.SequenceNode
			for _, n := range x {
				m, err := mapping(reflect.ValueOf(n), n.Kind)
				if err != nil {
					return nil, err
				}
				val.Content = append(val.Content, m)
			}
		case []schema.Reviewer:
			val.Kind = yaml.SequenceNode
			for _, r := range x {
				m, err := mapping(reflect.ValueOf(r), "")
				if err != nil {
					return nil, err
				}
				val.Content = append(val.Content, m)
			}
		case string:
			if key == "reviews" && kind == schema.KindFanout {
				// A fanout's reviews is a number (0 to switch the review off), which schema.Node holds as text.
				n, err := strconv.Atoi(x)
				if err != nil {
					return nil, fmt.Errorf("reviews %q is not a number", x)
				}
				val = &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(n)}
				break
			}
			if err := val.Encode(x); err != nil {
				return nil, err
			}
		default:
			if err := val.Encode(f.Interface()); err != nil {
				return nil, err
			}
		}
		out.Content = append(out.Content, scalar(key), val)
	}
	return out, nil
}

// duration writes d in the largest unit that holds it whole: h, m, s or ms (graph.schema.json's duration).
func duration(d schema.Duration) (string, error) {
	t := time.Duration(d)
	for _, u := range []struct {
		unit time.Duration
		name string
	}{{time.Hour, "h"}, {time.Minute, "m"}, {time.Second, "s"}, {time.Millisecond, "ms"}} {
		if t > 0 && t%u.unit == 0 {
			return strconv.FormatInt(int64(t/u.unit), 10) + u.name, nil
		}
	}
	return "", fmt.Errorf("%s is not a whole number of milliseconds above zero", t)
}
