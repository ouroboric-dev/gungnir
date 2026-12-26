package gungnir

import (
	"slices"
	"strings"
	"testing"
)

// The UI gate is an approval point a person decides (spec §7.1), not a hard one: like design, an operator may
// override it in unattended mode only.
func TestUIIsASoftApprovalPoint(t *testing.T) {
	if GateUI != "ui" || !GateUI.Known() || GateUI.Hard() {
		t.Errorf("ui: %q known %v, hard %v; want a known, soft approval point", GateUI, GateUI.Known(), GateUI.Hard())
	}
}

// The scenarios gate (change binding-contract-and-scenarios, spec §7.1) is a soft approval point: it stops in
// step-by-step and key-points and passes on its own in unattended mode, a row Odin's table holds. It adds a stop and
// changes no other.
func TestScenariosIsASoftApprovalPoint(t *testing.T) {
	if GateScenarios != "scenarios" || !GateScenarios.Known() || GateScenarios.Hard() {
		t.Errorf("scenarios: %q known %v, hard %v; want a known, soft approval point", GateScenarios, GateScenarios.Known(), GateScenarios.Hard())
	}
	want := []Gate{GateDesign, GateSpec, GateUI, GateScenarios, GatePlan, GateFeature, GateMerge, GatePointer, GatePointerContract, GateEscalation,
		GateDeployProd, GateStoreSubmit, GateRealSecrets, GateBudgetCap, GateExternalInput, GatePolicyViolation, GateShrinkGuard,
		GateGuardrailChange, GateRepoAdmin, GatePartDone}
	if got := Gates(); !slices.Equal(got, want) {
		t.Errorf("Gates() = %v, want %v", got, want)
	}
}

// The named test of change task remote-creates-repos-T001.
func TestRepoAdminIsHard(t *testing.T) {
	if GateRepoAdmin != "repo-admin" || !GateRepoAdmin.Known() || !GateRepoAdmin.Hard() {
		t.Errorf("repo-admin: known %v, hard %v; want a known, hard approval point", GateRepoAdmin.Known(), GateRepoAdmin.Hard())
	}
}

// A run of several parts stops before a part that waits for a merge (change changes-across-repositories, R7). It is a
// hard approval point, so it stops in every mode; TestPartDoneTakesNoOverride holds that no config changes it.
func TestPartDoneAlwaysStops(t *testing.T) {
	if GatePartDone != "part-done" || !GatePartDone.Known() || !GatePartDone.Hard() {
		t.Errorf("part-done: %q known %v, hard %v; want a known, hard approval point", GatePartDone, GatePartDone.Known(), GatePartDone.Hard())
	}
}

func TestRepoValidate(t *testing.T) {
	good := Repo{Owner: "ouroboric-dev", Name: "gallery-api", Visibility: VisibilityPrivate,
		Description: "the gallery's API", Path: "repos/api", Files: map[string][]byte{"LICENSE": []byte("MIT\n")}}
	if err := good.Validate(); err != nil {
		t.Fatalf("good repo: %v", err)
	}
	bad := map[string]func(*Repo){
		"no owner":            func(r *Repo) { r.Owner = "" },
		"a name with a slash": func(r *Repo) { r.Name = "a/b" },
		"unknown visibility":  func(r *Repo) { r.Visibility = "internal" },
		"a path that climbs":  func(r *Repo) { r.Path = "../api" },
		"no first commit":     func(r *Repo) { r.Files = nil },
		"a file that climbs":  func(r *Repo) { r.Files = map[string][]byte{"../x": nil} },
		"a file in .git":      func(r *Repo) { r.Files = map[string][]byte{".git/hooks/pre-commit": nil} },
	}
	for name, change := range bad {
		r := good
		change(&r)
		if err := r.Validate(); err == nil {
			t.Errorf("%s: Validate() = nil, want an error", name)
		}
	}
	if err := (Repo{}).Validate(); err == nil || !strings.Contains(err.Error(), "owner") {
		t.Errorf("empty repo: Validate() = %v, want it to name the owner", err)
	}
}
