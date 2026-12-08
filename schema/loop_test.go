package schema

import (
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

func TestTheLoopContractsReadTheirFixtures(t *testing.T) {
	runFixtures(t, map[string]fixtureKind{
		"review":    {ContractReview, roundTrip[Review]},
		"implement": {ContractImplement, roundTrip[Implement]},
		"check":     {ContractCheck, roundTrip[CheckResult]},
	})
}

func TestAReviewTakesAClaimAtTheLimitAndNotOver(t *testing.T) {
	doc := func(n int) []byte {
		return []byte(`{"findings":[{"id":"a","source":"s","severity":"major","location":"a.go:1","claim":"` +
			strings.Repeat("c", n) + `","status":"open"}]}`)
	}
	if _, err := Decode[Review](ContractReview, doc(gungnir.MaxClaim)); err != nil {
		t.Errorf("a claim at the limit: %v", err)
	}
	if _, err := Decode[Review](ContractReview, doc(gungnir.MaxClaim+1)); err == nil {
		t.Error("a claim over the limit is read")
	}
}

func TestAnImplementTakesEveryDisputeFieldAtTheLimitAndNotOver(t *testing.T) {
	doc := func(id, check, test, evidence string) []byte {
		return []byte(`{"summary":"s","disputes":[{"id":"` + id + `","check":"` + check + `","test":"` + test +
			`","evidence":"` + evidence + `"}]}`)
	}
	r := strings.Repeat
	if _, err := Decode[Implement](ContractImplement, doc(r("i", gungnir.MaxID), r("c", gungnir.MaxDisputeCheck), r("t", 1000), r("é", gungnir.MaxEvidence))); err != nil {
		t.Errorf("a dispute at every limit: %v", err)
	}
	for name, data := range map[string][]byte{
		"an id too long":    doc(r("i", gungnir.MaxID+1), "c", "t", "e"),
		"a check too long":  doc("a", r("c", gungnir.MaxDisputeCheck+1), "t", "e"),
		"a test too long":   doc("a", "c", r("t", 1001), "e"),
		"evidence too long": doc("a", "c", "t", r("e", gungnir.MaxEvidence+1)),
	} {
		if _, err := Decode[Implement](ContractImplement, data); err == nil {
			t.Errorf("%s: the dispute is read", name)
		}
	}
	var many []string
	for i := 0; i <= gungnir.MaxDisputes; i++ {
		many = append(many, `{"id":"d`+r("x", i)+`","check":"c","test":"t","evidence":"e"}`)
	}
	if _, err := Decode[Implement](ContractImplement, []byte(`{"summary":"s","disputes":[`+strings.Join(many, ",")+`]}`)); err == nil {
		t.Error("more disputes than the limit are read")
	}
}

func TestACheckResultTakesFiveHundredFailuresAndNoMore(t *testing.T) {
	doc := func(n int) []byte {
		f := strings.Repeat(`{"kind":"test","message":"m"},`, n)
		return []byte(`{"check":"test","passed":false,"exit_code":1,"timed_out":false,"duration_ms":1,"failures":[` + strings.TrimSuffix(f, ",") + `]}`)
	}
	if _, err := Decode[CheckResult](ContractCheck, doc(500)); err != nil {
		t.Errorf("500 failures: %v", err)
	}
	if _, err := Decode[CheckResult](ContractCheck, doc(501)); err == nil {
		t.Error("501 failures are read")
	}
}

// A check that could not reach a service the sandbox gives it says so with the kind service (spec §9.5): the
// result is read, and ServiceUnavailable tells it from a failure of the work.
func TestACheckResultTakesTheKindService(t *testing.T) {
	doc := func(failures string) []byte {
		return []byte(`{"check":"integration","passed":false,"exit_code":1,"timed_out":false,"duration_ms":1,"failures":[` + failures + `]}`)
	}
	service := `{"kind":"service","message":"postgres at postgres:5432 did not answer in 60s"}`
	test := `{"kind":"test","test":"TestStore","message":"got 500"}`
	for name, tc := range map[string]struct {
		failures string
		want     bool
	}{
		"one service failure":  {service, true},
		"two service failures": {service + "," + service, true},
		"a test failure too":   {service + "," + test, false},
		"only a test failure":  {test, false},
	} {
		r, err := Decode[CheckResult](ContractCheck, doc(tc.failures))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if got := r.ServiceUnavailable(); got != tc.want {
			t.Errorf("%s: ServiceUnavailable() = %v, want %v", name, got, tc.want)
		}
	}
	if FailureService != "service" {
		t.Errorf("FailureService = %q", FailureService)
	}
	passed := CheckResult{Check: "integration", Passed: true}
	if passed.ServiceUnavailable() {
		t.Error("a check that passed says its service did not answer")
	}
	// A failed check with no failure listed (a crash, a timeout) is not a service that did not answer.
	if (&CheckResult{Check: "integration", ExitCode: 1}).ServiceUnavailable() {
		t.Error("a failed check with no failure says its service did not answer")
	}
	if _, err := Decode[CheckResult](ContractCheck, doc(`{"kind":"services","message":"m"}`)); err == nil {
		t.Error("an unknown kind is read")
	}
}
