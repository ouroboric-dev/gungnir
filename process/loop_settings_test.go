package process

import (
	"strings"
	"testing"
)

// A loop's settings full, checks_first and when reach the flat loop node, from a loop part or an inline loop node;
// a loop without them expands as before; an agent node of a part graph with when: last-task is refused.
func TestExpandLoopSettings(t *testing.T) {
	last := func(res *Resolved) (full string, checksFirst bool, when string) {
		n := res.Flat.Nodes[len(res.Flat.Nodes)-1].Body[0]
		return n.Full, n.ChecksFirst, n.When
	}
	voluspaFor := voluspa("software", software)

	plain := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaFor}))
	if f, c, w := last(plain); f != "" || c || w != "" {
		t.Errorf("a loop with no settings: Full %q, ChecksFirst %v, When %q, want none", f, c, w)
	}

	part := jormungandr.with(tree{"loops/implement/loop.yaml": strings.Replace(jormungandr["loops/implement/loop.yaml"],
		"timeout: 30m\n", "timeout: 30m\nfull: last\nchecks_first: true\n", 1)})
	res := mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": part, "voluspa": voluspaFor}))
	if f, c, w := last(res); f != "last" || !c || w != "" {
		t.Errorf("a loop part: Full %q, ChecksFirst %v, When %q, want last, true, empty", f, c, w)
	}

	inline := func(settings string) string {
		return strings.Replace(software, "      - id: implement\n        loop: jormungandr/implement\n",
			"      - { id: implement, kind: loop, realm: leaf, role: implementer, "+settings+"input: [task, refusal], output: ygg.implement/v1 }\n", 1)
	}
	res = mustResolve(t, request("voluspa/software", map[string]tree{"jormungandr": jormungandr,
		"voluspa": voluspaOf(graphOf("software", "", inline("full: task, checks_first: false, when: last-task, ")))}))
	if f, c, w := last(res); f != "task" || c || w != "last-task" {
		t.Errorf("an inline loop: Full %q, ChecksFirst %v, When %q, want task, false, last-task", f, c, w)
	}

	agent := strings.Replace(software, "      - id: implement\n        loop: jormungandr/implement\n",
		"      - { id: implement, kind: agent, role: implementer, prompt: prompts/design.md, when: last-task, input: [task, refusal], output: ygg.implement/v1 }\n", 1)
	_, err := Resolve(request("voluspa/software", map[string]tree{"jormungandr": jormungandr, "voluspa": voluspaOf(graphOf("software", "", agent))}))
	wantErr(t, "an agent node with when: last-task", err, "additional properties 'when' not allowed")
}
