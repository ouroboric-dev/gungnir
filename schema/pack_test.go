package schema

import (
	"strings"
	"testing"
)

// leaf.captures names the check of the ladder that photographs screens (delta §9.4).
func TestCapturesNamesACheckOfTheLeaf(t *testing.T) {
	ui := strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: unit\n", 1)
	p, err := LoadPack(recipeRealm(t, ui))
	if err != nil {
		t.Fatalf("LoadPack() = %v", err)
	}
	if p.Leaf.Captures != "unit" {
		t.Errorf("Captures = %q, want unit", p.Leaf.Captures)
	}
	if p, err = LoadPack(recipeRealm(t, recipe)); err != nil || p.Leaf.Captures != "" {
		t.Errorf("a leaf with no captures: %v, %q", err, p.Leaf.Captures)
	}
	extra := strings.Replace(recipe, "checks:\n  lint:", "checks:\n  shots: [echo, shots]\n  lint:", 1)
	for name, c := range map[string]struct{ pack, want string }{
		"a check the pack does not define": {strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: shots\n", 1), "leaf.captures names \"shots\", which is not in leaf.checks"},
		"a check the leaf does not run":    {strings.Replace(extra, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: shots\n", 1), "leaf.captures names \"shots\", which is not in leaf.checks"},
		"a name that is not a check name":  {strings.Replace(recipe, "  checks: [lint, unit]\n", "  checks: [lint, unit]\n  captures: Unit\n", 1), "captures"},
		"captures with no leaf":            {"name: x\nversion: 0.1.0\ncaptures: unit\n", "captures"},
	} {
		if _, err := LoadPack(recipeRealm(t, c.pack)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: LoadPack() = %v, want an error containing %q", name, err, c.want)
		}
	}
}
