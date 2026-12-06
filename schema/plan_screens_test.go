package schema

import (
	"encoding/json"
	"strings"
	"testing"
)

const (
	viewHome   = `{"screen": "home"}`
	viewFailed = `{"screen": "viewer", "state": "expired", "answer": {"method": "GET", "path": "/api/links/{token}", "status": 410}}`
)

// withScreens returns the valid two-task plan with the first task's screens set to the given views.
func withScreens(t *testing.T, views ...string) []byte {
	t.Helper()
	data, err := json.Marshal(planFixture(t))
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(string(data), `"depends_on":[]`, `"depends_on":[],"screens":[`+strings.Join(views, ",")+`]`, 1)
	if doc == string(data) {
		t.Fatal("nothing replaced")
	}
	return []byte(doc)
}

func TestATaskListsAtMostThreeViews(t *testing.T) {
	p, err := Decode[Plan](ContractPlan, withScreens(t, viewHome, viewFailed))
	if err != nil {
		t.Fatalf("Decode() = %v", err)
	}
	v := p.Tasks[0].Screens
	if len(v) != 2 || v[0].Screen != "home" || v[1].State != "expired" || v[1].Answer == nil || v[1].Answer.Method != "GET" || v[1].Answer.Status != 410 {
		t.Fatalf("Screens = %+v", v)
	}
	if f := FeaturesFromPlan(p); len(f[0].Screens) != 2 || f[0].Screens[1].Answer.Path != "/api/links/{token}" {
		t.Errorf("the feature lost the views: %+v", f[0].Screens)
	}
	for name, c := range map[string]struct {
		views []string
		want  string
	}{
		"four views":                 {[]string{viewHome, `{"screen": "a"}`, `{"screen": "b"}`, `{"screen": "c"}`}, "/tasks/0/screens"},
		"a state with no answer":     {[]string{`{"screen": "viewer", "state": "expired"}`}, "answer"},
		"an answer with no state":    {[]string{`{"screen": "viewer", "answer": {"method": "GET", "path": "/x", "status": 410}}`}, "/tasks/0/screens/0"},
		"a method nobody knows":      {[]string{strings.Replace(viewFailed, "GET", "FETCH", 1)}, "method"},
		"a status out of range":      {[]string{strings.Replace(viewFailed, "410", "99", 1)}, "status"},
		"a path with no slash":       {[]string{strings.Replace(viewFailed, "/api/links/{token}", "links", 1)}, "path"},
		"an unknown field":           {[]string{`{"screen": "home", "mode": "dark"}`}, "mode"},
		"a screen id that is a path": {[]string{`{"screen": "../home"}`}, "screen"},
	} {
		if _, err := Decode[Plan](ContractPlan, withScreens(t, c.views...)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

func TestTheFeaturesFileHoldsTheViews(t *testing.T) {
	p, err := Decode[Plan](ContractPlan, withScreens(t, viewFailed))
	if err != nil {
		t.Fatal(err)
	}
	file := Features{Run: "r", Source: "plan.json", SourceSHA256: strings.Repeat("a", 64)}
	for _, f := range FeaturesFromPlan(p) {
		file.Tasks = append(file.Tasks, FeatureRecord{Feature: f, Status: TaskTodo})
	}
	path := t.TempDir() + "/features.json"
	if err := file.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := LoadFeatures(path)
	if err != nil {
		t.Fatalf("LoadFeatures() = %v", err)
	}
	if v := got.Tasks[0].Screens; len(v) != 1 || v[0].State != "expired" || v[0].Answer.Status != 410 || len(got.Tasks[1].Screens) != 0 {
		t.Errorf("Screens = %+v", v)
	}
}
