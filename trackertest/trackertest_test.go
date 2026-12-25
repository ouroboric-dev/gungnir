package trackertest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

const sampleToken = "sample-token-123"

var adapterPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "trackertest-adapter")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	adapterPath = filepath.Join(dir, "adapter")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", adapterPath, "./testdata/adapter").CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build: %v\n%s", err, out)
		_ = os.RemoveAll(dir)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

type sampleSetup struct{ tr *sampleTracker }

func (s *sampleSetup) Seed(_ context.Context, req SeedRequest) (Seeded, error) {
	if s.tr != nil {
		s.tr.srv.Close()
	}
	s.tr = newSampleTracker(sampleToken)
	var out Seeded
	for _, it := range req.Items {
		state, ok := sampleStates[it.Stage]
		if !ok {
			return Seeded{}, fmt.Errorf("unknown stage %q", it.Stage)
		}
		out.Keys = append(out.Keys, s.tr.add(it.Title, it.Body, state))
		out.States = append(out.States, state)
	}
	if req.ManyPages && len(out.States) > 0 {
		state := out.States[0]
		for s.tr.count(state) < 2*samplePageSize+1 {
			n := len(out.Keys) + 1
			out.Keys = append(out.Keys, s.tr.add(fmt.Sprintf("filler %d", n), "", state))
			out.States = append(out.States, state)
		}
	}
	out.Missing = "ITEM-999999"
	out.Target = &gungnir.TrackerTarget{URL: s.tr.srv.URL, Scope: "sample", Settings: map[string]string{"copy": "kept"}}
	out.Token = sampleToken
	return out, nil
}

func (s *sampleSetup) Inspect(_ context.Context, key string) (Inspection, error) {
	if s.tr == nil {
		return Inspection{}, errors.New("no tracker seeded")
	}
	in, ok := s.tr.inspect(key)
	if !ok {
		return Inspection{}, fmt.Errorf("no item %s", key)
	}
	return in, nil
}

func (s *sampleSetup) Fault(_ context.Context, kind FaultKind) (FaultPlan, error) {
	switch kind {
	case FaultCredentialRefused:
		return FaultPlan{Token: "refused-token"}, nil
	case FaultRateLimited:
		s.tr.limited.Store(true)
		return FaultPlan{}, nil
	case FaultWriteRefused:
		s.tr.writeRefused.Store(true)
		return FaultPlan{}, nil
	case FaultTransitionRefused:
		s.tr.transitionRefused.Store(true)
		return FaultPlan{}, nil
	case FaultNotSent:
		s.tr.notSent.Store(true)
		return FaultPlan{}, nil
	case FaultStale:
		s.tr.stale.Store(true)
		return FaultPlan{}, nil
	case FaultUnreachable:
		dead := httptest.NewServer(http.NotFoundHandler())
		u := dead.URL
		dead.Close()
		return FaultPlan{Target: &gungnir.TrackerTarget{URL: u, Scope: "sample"}}, nil
	}
	return FaultPlan{}, ErrUnsupported
}

// BadSettings names a value that the sample adapter does not take.
func (s *sampleSetup) BadSettings(context.Context) (map[string]string, error) {
	return map[string]string{"copy": "lost"}, nil
}

func (s *sampleSetup) Cleanup(context.Context) error {
	if s.tr != nil {
		s.tr.srv.Close()
		s.tr = nil
	}
	return nil
}

func (s *sampleSetup) Label(_ context.Context, key, word string) error {
	if s.tr == nil {
		return errors.New("no tracker seeded")
	}
	if !s.tr.label(key, word) {
		return fmt.Errorf("no item %s", key)
	}
	return nil
}

func cfgFor(timeout time.Duration, args ...string) Config {
	return Config{Program: adapterPath, Args: args, Setup: &sampleSetup{}, Timeout: timeout}
}

func describeOf(t *testing.T, cfg Config) CaseResult {
	t.Helper()
	rep, err := Check(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Cases {
		if c.Name == "describe" {
			return c
		}
	}
	t.Fatal("no describe case")
	return CaseResult{}
}

func TestCheckSampleAdapterDescribe(t *testing.T) {
	c := describeOf(t, cfgFor(5*time.Second))
	if c.Status != Passed {
		t.Fatalf("describe = %+v", c)
	}
}

func caseOf(t *testing.T, cfg Config, name string) CaseResult {
	t.Helper()
	rep, err := Check(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Cases {
		if c.Name == name {
			return c
		}
	}
	t.Fatalf("no %s case", name)
	return CaseResult{}
}

func TestCheckSampleAdapterPasses(t *testing.T) {
	rep, err := Check(context.Background(), cfgFor(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, c := range rep.Cases {
		names = append(names, c.Name)
		if c.Status != Passed {
			t.Errorf("%s = %+v", c.Name, c)
		}
	}
	want := []string{"describe", "required-fields", "list-pages",
		"write-refused", "update-moved", "update-once", "update-edit", "add-once", "delete",
		"errors/not_found", "errors/credential_refused", "errors/rate_limited", "errors/unreachable", "errors/unknown_state", "errors/transition_refused",
		"credential-redirect", "hostile-body", "read-after-write", "unmapped-label",
		"version-refused", "settings-refused", "not-sent", "stale-read", "credential-not-in-output", "abilities"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("cases %v, want %v", names, want)
	}
}

func TestBrokenAdapterFailsItsCase(t *testing.T) {
	for _, tc := range []struct{ brk, caseName, word string }{
		{"describe", "describe", "versions"},
		{"required-fields", "required-fields", "title is empty"},
		{"list-pages", "list-pages", "missing"},
		{"write-refused", "write-refused", "no error"},
		{"update-moved", "update-moved", "moved"},
		{"update-once", "update-once", "update: the same id sent twice left 2 comments on ITEM-1, want 1"},
		{"update-edit", "update-edit", "body"},
		{"add-once", "add-once", `add: the same id sent twice made 2 items titled "trackertest add-once", want 1`},
		{"delete", "delete", "get answers the item after delete, want not_found"},
		{"errors/not_found", "errors/not_found", "want error kind not_found, got unreachable"},
		{"errors/credential_refused", "errors/credential_refused", "get: want error kind credential_refused, got invalid"},
		{"errors/rate_limited", "errors/rate_limited", "get: want error kind rate_limited, got unreachable"},
		{"errors/unreachable", "errors/unreachable", "get: want error kind unreachable, got not_found"},
		{"errors/unknown_state", "errors/unknown_state", "update: want error kind unknown_state, got transition_refused"},
		{"errors/transition_refused", "errors/transition_refused", "update: want error kind transition_refused, got unknown_state"},
		{"credential-redirect", "credential-redirect", "the credential reached the host of a redirect"},
		{"hostile-body", "hostile-body", "offset"},
		{"read-after-write", "read-after-write", "title"},
		{"credential-not-in-output", "credential-not-in-output", "get: the credential appears in standard error"},
		{"abilities", "abilities", "can.comment is claimed but update-once was failed"},
	} {
		t.Run(tc.brk, func(t *testing.T) {
			c := caseOf(t, cfgFor(10*time.Second, "-break="+tc.brk), tc.caseName)
			if c.Status != Failed || !strings.Contains(c.Reason, tc.word) {
				t.Fatalf("%s = %+v, want failed with %q", tc.caseName, c, tc.word)
			}
			if strings.Contains(c.Reason, sampleToken) {
				t.Fatal("the reason holds the token")
			}
		})
	}
}

func TestAnswersThatBreakTheProtocol(t *testing.T) {
	for _, tc := range []struct{ arg, want string }{
		{"-answer=none", "no answer"},
		{"-answer=garbage", "does not parse"},
		{"-answer=schema", "does not match the protocol"},
		{"-answer=hang", "timed out after"},
	} {
		t.Run(tc.arg, func(t *testing.T) {
			timeout := 5 * time.Second
			if tc.arg == "-answer=hang" {
				timeout = time.Second
			}
			c := describeOf(t, cfgFor(timeout, tc.arg))
			if c.Status != Failed || !strings.Contains(c.Reason, tc.want) {
				t.Fatalf("describe = %+v, want failed with %q", c, tc.want)
			}
			if strings.Contains(c.Reason, sampleToken) {
				t.Fatal("the reason holds the token")
			}
		})
	}
}

func TestAdapterEnvironment(t *testing.T) {
	t.Setenv("TRACKERTEST_LEAK", "x")
	cfg := cfgFor(5*time.Second, "-answer=env")
	cfg.Env = []string{"KEPT=1"}
	ans, err := runOne(context.Background(), cfg, &state{}, sampleToken, gungnir.TrackerRequest{Op: gungnir.TrackerOpDescribe})
	if err != nil {
		t.Fatal(err)
	}
	names := strings.Split(ans.Tracker, ",")
	has := func(n string) bool {
		for _, x := range names {
			if x == n {
				return true
			}
		}
		return false
	}
	if !has(TokenEnv) || !has("KEPT") {
		t.Errorf("environment %v lacks %s or KEPT", names, TokenEnv)
	}
	if has("TRACKERTEST_LEAK") {
		t.Errorf("environment %v holds TRACKERTEST_LEAK", names)
	}
}

func TestConfigErrors(t *testing.T) {
	_, err := Check(context.Background(), Config{Setup: &sampleSetup{}})
	if err == nil || err.Error() != "trackertest: config: program is empty" {
		t.Errorf("empty program: %v", err)
	}
	_, err = Check(context.Background(), Config{Program: adapterPath})
	if err == nil || err.Error() != "trackertest: config: setup is nil" {
		t.Errorf("nil setup: %v", err)
	}
	start := time.Now()
	c := describeOf(t, cfgFor(time.Second, "-answer=hang"))
	if c.Status != Failed || time.Since(start) > 20*time.Second {
		t.Errorf("hang: %+v after %s", c, time.Since(start))
	}
}

// unsupportedSetup wraps the sample setup and can neither inspect nor provoke a fault.
type unsupportedSetup struct{ *sampleSetup }

func (unsupportedSetup) Inspect(context.Context, string) (Inspection, error) {
	return Inspection{}, ErrUnsupported
}

func (unsupportedSetup) Fault(context.Context, FaultKind) (FaultPlan, error) {
	return FaultPlan{}, ErrUnsupported
}

func TestUnsupportedSetupSkips(t *testing.T) {
	cfg := cfgFor(10 * time.Second)
	cfg.Setup = unsupportedSetup{&sampleSetup{}}
	for name, reason := range map[string]string{
		"update-once":               "the setup cannot inspect the tracker (Inspect: unsupported)",
		"update-edit":               "the setup cannot inspect the tracker (Inspect: unsupported)",
		"delete":                    "the setup cannot inspect the tracker (Inspect: unsupported)",
		"write-refused":             "the setup cannot provoke a refused write (Fault: unsupported)",
		"errors/credential_refused": "the setup cannot provoke a refused credential (Fault: unsupported)",
		"errors/rate_limited":       "the setup cannot provoke a rate limit (Fault: unsupported)",
		"errors/unreachable":        "the setup cannot provoke an unreachable tracker (Fault: unsupported)",
		"errors/transition_refused": "the setup cannot provoke a refused transition (Fault: unsupported)",
	} {
		t.Run(name, func(t *testing.T) {
			c := caseOf(t, cfg, name)
			if c.Status != Skipped || c.Reason != reason {
				t.Fatalf("%s = %+v, want skipped with %q", name, c, reason)
			}
		})
	}
}

func TestRunNamesSubtests(t *testing.T) {
	var got Report
	t.Run("run", func(t *testing.T) {
		got = Run(t, cfgFor(10*time.Second))
	})
	want, err := Check(context.Background(), cfgFor(10*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Cases) != 25 || len(got.Cases) != len(want.Cases) {
		t.Fatalf("Run reported %d cases, Check %d, want 25", len(got.Cases), len(want.Cases))
	}
	for i, c := range got.Cases {
		if c.Name != want.Cases[i].Name || c.Status != want.Cases[i].Status {
			t.Errorf("case %d: Run %+v, Check %+v", i, c, want.Cases[i])
		}
	}
}

// noURLSetup seeds a target without url.
type noURLSetup struct{ *sampleSetup }

func (s noURLSetup) Seed(ctx context.Context, req SeedRequest) (Seeded, error) {
	out, err := s.sampleSetup.Seed(ctx, req)
	out.Target = &gungnir.TrackerTarget{Scope: "sample"}
	return out, err
}

func TestCredentialRedirectSkipsWithoutURL(t *testing.T) {
	cfg := cfgFor(10 * time.Second)
	cfg.Setup = noURLSetup{&sampleSetup{}}
	c := caseOf(t, cfg, "credential-redirect")
	if c.Status != Skipped || c.Reason != "the seeded target has no url" {
		t.Fatalf("credential-redirect = %+v", c)
	}
}

func TestAbilitiesNamesSkippedCase(t *testing.T) {
	cfg := cfgFor(10 * time.Second)
	cfg.Setup = unsupportedSetup{&sampleSetup{}}
	c := caseOf(t, cfg, "abilities")
	want := "can.comment is claimed but update-once was skipped: the setup cannot inspect the tracker (Inspect: unsupported)"
	if c.Status != Failed || !strings.Contains(c.Reason, want) {
		t.Fatalf("abilities = %+v, want failed with %q", c, want)
	}
	wantEdit := "can.edit is claimed but update-edit was skipped"
	if !strings.Contains(c.Reason, wantEdit) {
		t.Fatalf("abilities = %+v, want %q", c, wantEdit)
	}
}

func TestAbilitiesFailsWhenDescribeFailed(t *testing.T) {
	c := caseOf(t, cfgFor(10*time.Second, "-break=describe"), "abilities")
	if c.Status != Failed || c.Reason != "describe failed" {
		t.Fatalf("abilities = %+v", c)
	}
}

func TestTokenEnvIsGungnirTrackerTokenEnv(t *testing.T) {
	t.Parallel()
	if TokenEnv != gungnir.TrackerTokenEnv {
		t.Fatalf("TokenEnv = %q", TokenEnv)
	}
}

func TestDeleteAnswers(t *testing.T) {
	for _, tc := range []struct {
		brk    string
		status Status
		reason string
	}{
		{"delete-unsupported", Passed, ""},
		{"delete-unsupported-removes", Failed, "delete ITEM-1: answered unsupported but get no longer finds the item"},
		{"delete-invalid", Failed, "delete: want no error or error kind unsupported, got invalid"},
	} {
		t.Run(tc.brk, func(t *testing.T) {
			c := caseOf(t, cfgFor(10*time.Second, "-break="+tc.brk), "delete")
			if c.Status != tc.status || c.Reason != tc.reason {
				t.Fatalf("delete = %+v, want %s with %q", c, tc.status, tc.reason)
			}
		})
	}
}

// findingSetup is a setup whose Inspect still finds every item.
type findingSetup struct{ *sampleSetup }

func (findingSetup) Inspect(context.Context, string) (Inspection, error) { return Inspection{}, nil }

func TestDeleteFailsWhenInspectFindsItem(t *testing.T) {
	cfg := cfgFor(10 * time.Second)
	cfg.Setup = findingSetup{&sampleSetup{}}
	c := caseOf(t, cfg, "delete")
	if c.Status != Failed || c.Reason != "delete ITEM-1: Inspect still finds the item" {
		t.Fatalf("delete = %+v", c)
	}
}

func TestDeleteFailsWhenOtherItemGone(t *testing.T) {
	cfg := cfgFor(10 * time.Second)
	cfg.Setup = &wipeSetup{&sampleSetup{}}
	c := caseOf(t, cfg, "delete")
	if c.Status != Failed || !strings.Contains(c.Reason, "delete ITEM-1: get of ITEM-2 answers") {
		t.Fatalf("delete = %+v", c)
	}
}

// wipeSetup seeds a tracker whose delete removes every item.
type wipeSetup struct{ *sampleSetup }

func (w *wipeSetup) Seed(ctx context.Context, req SeedRequest) (Seeded, error) {
	out, err := w.sampleSetup.Seed(ctx, req)
	w.tr.wipe = true
	return out, err
}

func TestAbilitiesFailsWhenUnknownStateFailed(t *testing.T) {
	c := caseOf(t, cfgFor(10*time.Second, "-break=errors/unknown_state"), "abilities")
	want := "can.state is claimed but errors/unknown_state was failed"
	if c.Status != Failed || !strings.Contains(c.Reason, want) {
		t.Fatalf("abilities = %+v, want failed with %q", c, want)
	}
}

func TestDeniedAbilityAnswersUnsupported(t *testing.T) {
	for _, tc := range []struct{ ability, caseName string }{
		{"comment", "update-once"}, {"edit", "update-edit"}, {"state", "update-moved"}, {"add", "add-once"}, {"delete", "delete"},
	} {
		t.Run(tc.ability, func(t *testing.T) {
			c := caseOf(t, cfgFor(10*time.Second, "-deny="+tc.ability), tc.caseName)
			if c.Status != Passed {
				t.Fatalf("%s = %+v, want passed", tc.caseName, c)
			}
		})
	}
}

func TestDeniedAbilityBrokenFails(t *testing.T) {
	for _, tc := range []struct{ ability, caseName string }{
		{"comment", "update-once"}, {"edit", "update-edit"}, {"state", "update-moved"}, {"add", "add-once"}, {"delete", "delete"},
	} {
		t.Run(tc.ability, func(t *testing.T) {
			c := caseOf(t, cfgFor(10*time.Second, "-deny-broken="+tc.ability), tc.caseName)
			if c.Status != Failed || !strings.Contains(c.Reason, "unsupported") || !strings.Contains(c.Reason, "can."+tc.ability) {
				t.Fatalf("%s = %+v, want failed naming unsupported and can.%s", tc.caseName, c, tc.ability)
			}
		})
	}
}

func TestDeniedAbilitySkipsDependentCases(t *testing.T) {
	for ability, names := range map[string][]string{
		"comment": {"write-refused"},
		"state":   {"errors/unknown_state", "errors/transition_refused"},
		"add":     {"hostile-body", "read-after-write"},
	} {
		for _, name := range names {
			t.Run(ability+"/"+name, func(t *testing.T) {
				c := caseOf(t, cfgFor(10*time.Second, "-deny="+ability), name)
				if c.Status != Skipped {
					t.Fatalf("%s = %+v, want skipped", name, c)
				}
			})
		}
	}
}

func TestDescribeFailedSkipsAbilityCases(t *testing.T) {
	for _, name := range []string{"update-once", "update-edit", "update-moved", "add-once", "delete"} {
		c := caseOf(t, cfgFor(10*time.Second, "-break=describe"), name)
		if c.Status != Skipped || c.Reason != "describe failed" {
			t.Errorf("%s = %+v, want skipped with describe failed", name, c)
		}
	}
}

func TestUnknownDenyAbilityExits(t *testing.T) {
	out, err := exec.Command(adapterPath, "-deny=fly").CombinedOutput()
	if err == nil || !strings.Contains(string(out), "fly") {
		t.Fatalf("err = %v, out = %q", err, out)
	}
}

func TestEveryRequestCarriesMappedStates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "requests")
	if _, err := Check(context.Background(), cfgFor(10*time.Second, "-record="+path)); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) == 0 || lines[0] == "" {
		t.Fatal("no request recorded")
	}
	var first struct {
		Op string `json:"op"`
	}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil || first.Op != "describe" {
		t.Fatalf("first request %q is not describe", lines[0])
	}
	for _, line := range lines {
		var r struct {
			MappedStates []string `json:"mapped_states"`
		}
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		if len(r.MappedStates) == 0 {
			t.Errorf("no mapped_states: %s", line)
		}
		seen := map[string]bool{}
		for _, w := range r.MappedStates {
			if seen[w] {
				t.Errorf("word %q twice: %s", w, line)
			}
			seen[w] = true
		}
		for _, w := range []string{"Triage", "Ready", "Doing", "Review", "Done", "Dropped"} {
			if !slices.Contains(r.MappedStates, w) {
				t.Errorf("mapped_states lacks %q: %s", w, line)
			}
		}
		// The probe of version-refused is the one request of a version that the protocol does not have.
		checked := line
		if strings.HasPrefix(line, `{"version":3,"op":"update",`) {
			checked = strings.Replace(line, `{"version":3,`, `{"version":2,`, 1)
		}
		if err := schema.ValidateTrackerRequest([]byte(checked)); err != nil {
			t.Errorf("schema: %v: %s", err, line)
		}
	}
}

func TestAdapterThatDoesNotKnowMappedStates(t *testing.T) {
	rep, err := Check(context.Background(), cfgFor(10*time.Second, "-own-request"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"describe", "required-fields", "read-after-write"} {
		found := false
		for _, c := range rep.Cases {
			if c.Name == name {
				found = true
				if c.Status != Passed {
					t.Errorf("%s = %+v", name, c)
				}
			}
		}
		if !found {
			t.Errorf("no case %s", name)
		}
	}
}

// plainSetup forwards only the four methods of Setup, so it is no LabelSetup.
type plainSetup struct{ inner *sampleSetup }

func (p plainSetup) Seed(ctx context.Context, req SeedRequest) (Seeded, error) {
	return p.inner.Seed(ctx, req)
}

func (p plainSetup) Inspect(ctx context.Context, key string) (Inspection, error) {
	return p.inner.Inspect(ctx, key)
}

func (p plainSetup) Fault(ctx context.Context, kind FaultKind) (FaultPlan, error) {
	return p.inner.Fault(ctx, kind)
}

func (p plainSetup) Cleanup(ctx context.Context) error { return p.inner.Cleanup(ctx) }

// labelFuncSetup is a sample setup whose Label is replaced.
type labelFuncSetup struct {
	*sampleSetup
	label func(s *sampleSetup, key, word string) error
}

func (l labelFuncSetup) Label(_ context.Context, key, word string) error {
	return l.label(l.sampleSetup, key, word)
}

func TestUnmappedLabel(t *testing.T) {
	t.Run("passes", func(t *testing.T) {
		if c := caseOf(t, cfgFor(10*time.Second), "unmapped-label"); c.Status != Passed {
			t.Fatalf("unmapped-label = %+v", c)
		}
	})
	t.Run("no LabelSetup", func(t *testing.T) {
		base, err := Check(context.Background(), cfgFor(10*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		cfg := cfgFor(10 * time.Second)
		cfg.Setup = plainSetup{&sampleSetup{}}
		rep, err := Check(context.Background(), cfg)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]CaseResult{}
		for _, c := range rep.Cases {
			got[c.Name] = c
		}
		c, ok := got["unmapped-label"]
		if !ok || c.Status != Skipped || !strings.Contains(c.Reason, "LabelSetup") {
			t.Fatalf("unmapped-label = %+v", c)
		}
		for _, b := range base.Cases {
			if b.Status == Passed && got[b.Name].Status == Failed {
				t.Errorf("%s = %+v", b.Name, got[b.Name])
			}
		}
	})
	for _, tc := range []struct {
		name   string
		label  func(s *sampleSetup, key, word string) error
		status Status
		prefix string
	}{
		{"unsupported", func(*sampleSetup, string, string) error { return fmt.Errorf("x: %w", ErrUnsupported) }, Skipped, ""},
		{"label error", func(*sampleSetup, string, string) error { return errors.New("boom") }, Failed, "label:"},
		{"wrong state", func(s *sampleSetup, key, word string) error {
			s.tr.mu.Lock()
			defer s.tr.mu.Unlock()
			it := s.tr.find(key)
			if it == nil {
				return errors.New("no item")
			}
			it.State = word
			return nil
		}, Failed, "get:"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := cfgFor(10 * time.Second)
			cfg.Setup = labelFuncSetup{&sampleSetup{}, tc.label}
			c := caseOf(t, cfg, "unmapped-label")
			if c.Status != tc.status || !strings.HasPrefix(c.Reason, tc.prefix) {
				t.Fatalf("unmapped-label = %+v", c)
			}
		})
	}
}

// recorded runs the suite with the sample adapter and returns the requests it sent.
func recorded(t *testing.T, setup Setup, args ...string) []gungnir.TrackerRequest {
	t.Helper()
	path := filepath.Join(t.TempDir(), "requests")
	cfg := cfgFor(10*time.Second, append(args, "-record="+path)...)
	cfg.Setup = setup
	if _, err := Check(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []gungnir.TrackerRequest
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		var r gungnir.TrackerRequest
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		out = append(out, r)
	}
	return out
}

// noSettingsSetup seeds a target without settings, as the setup of an adapter that takes none does.
type noSettingsSetup struct{ plainSetup }

func (s noSettingsSetup) Seed(ctx context.Context, req SeedRequest) (Seeded, error) {
	out, err := s.plainSetup.Seed(ctx, req)
	if out.Target != nil {
		out.Target.Settings = nil
	}
	return out, err
}

// uninspectableSetup is a sample setup that can provoke every fault and cannot inspect.
type uninspectableSetup struct{ *sampleSetup }

func (uninspectableSetup) Inspect(context.Context, string) (Inspection, error) {
	return Inspection{}, ErrUnsupported
}

// noFaultSetup is a sample setup that can provoke no fault and names no settings it can refuse.
type noFaultSetup struct{ *sampleSetup }

func (noFaultSetup) Fault(context.Context, FaultKind) (FaultPlan, error) {
	return FaultPlan{}, ErrUnsupported
}

func (noFaultSetup) BadSettings(context.Context) (map[string]string, error) {
	return nil, ErrUnsupported
}

// unseededSettingsSetup seeds a target without settings and names settings to refuse.
type unseededSettingsSetup struct{ *sampleSetup }

func (s unseededSettingsSetup) Seed(ctx context.Context, req SeedRequest) (Seeded, error) {
	out, err := s.sampleSetup.Seed(ctx, req)
	if out.Target != nil {
		out.Target.Settings = nil
	}
	return out, err
}

type wantCase struct {
	name   string
	setup  Setup
	args   []string
	status Status
	word   string
}

func checkCases(t *testing.T, caseName string, cases []wantCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := cfgFor(10*time.Second, tc.args...)
			if tc.setup != nil {
				cfg.Setup = tc.setup
			}
			c := caseOf(t, cfg, caseName)
			if c.Status != tc.status || !strings.Contains(c.Reason, tc.word) {
				t.Fatalf("%s = %+v, want %s with %q", caseName, c, tc.status, tc.word)
			}
			if strings.Contains(c.Reason, sampleToken) {
				t.Fatal("the reason holds the token")
			}
		})
	}
}

func TestVersionRefused(t *testing.T) {
	plain := func() Setup { return noSettingsSetup{plainSetup{&sampleSetup{}}} }
	checkCases(t, "version-refused", []wantCase{
		{"an adapter that lists 2", nil, nil, Passed, ""},
		{"an adapter that does not", plain(), []string{"-old"}, Passed, ""},
		{"2 adapter takes any version", nil, []string{"-break=version-refused"}, Failed, "invalid"},
		{"1 adapter takes version 2", plain(), []string{"-old", "-break=version-refused"}, Failed, "invalid"},
		{"an adapter that refuses in the version asked", plain(), []string{"-old", "-break=version-echoed"}, Failed, "version 2, want 1"},
		{"describe failed", nil, []string{"-break=describe"}, Skipped, "describe failed"},
		{"an adapter that writes and then refuses", nil, []string{"-break=refused-writes"}, Failed, "changed"},
		{"no inspect", uninspectableSetup{&sampleSetup{}}, nil, Passed, ""},
		{"no inspect, writes and refuses", uninspectableSetup{&sampleSetup{}}, []string{"-break=refused-writes"}, Failed, "changed"},
		{"no inspect, state alone, writes and refuses", uninspectableSetup{&sampleSetup{}}, []string{"-deny=edit,comment", "-break=refused-writes"}, Failed, "changed"},
		{"no inspect, comments alone", uninspectableSetup{&sampleSetup{}}, []string{"-deny=edit,state"}, Skipped, "not checked"},
		{"no inspect, nothing to change", uninspectableSetup{&sampleSetup{}}, []string{"-deny=edit,state,comment"}, Passed, ""},
	})
	for _, tc := range []struct {
		name  string
		setup Setup
		args  []string
		want  int
	}{
		{"one it does not list", &sampleSetup{}, nil, 3},
		{"2 for an adapter of version 1", plain(), []string{"-old"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sent []int
			for _, r := range recorded(t, tc.setup, tc.args...) {
				if r.Comment == refusedVersionText {
					sent = append(sent, r.Version)
				}
			}
			if !slices.Equal(sent, []int{tc.want}) {
				t.Errorf("sent versions %v, want [%d]", sent, tc.want)
			}
		})
	}
}

func TestSettingsRefused(t *testing.T) {
	checkCases(t, "settings-refused", []wantCase{
		{"passes", nil, nil, Passed, ""},
		{"an adapter that takes any setting", nil, []string{"-break=settings-refused"}, Failed, "invalid"},
		{"a setup that is no SettingsSetup", plainSetup{&sampleSetup{}}, nil, Skipped, "SettingsSetup"},
		{"a setup that cannot name any", noFaultSetup{&sampleSetup{}}, nil, Skipped, "unsupported"},
		{"an adapter that writes and then refuses", nil, []string{"-break=refused-writes"}, Failed, "changed"},
		{"no inspect", uninspectableSetup{&sampleSetup{}}, nil, Passed, ""},
		{"no inspect, writes and refuses", uninspectableSetup{&sampleSetup{}}, []string{"-break=refused-writes"}, Failed, "changed"},
		{"no inspect, comments alone", uninspectableSetup{&sampleSetup{}}, []string{"-deny=edit,state"}, Skipped, "not checked"},
		{"an adapter of version 1 whose setup names settings", unseededSettingsSetup{&sampleSetup{}}, []string{"-old"}, Failed, "version 2"},
	})
	t.Run("a seeded target with settings is asked in version 2, describe in version 1 without them", func(t *testing.T) {
		var withSettings int
		for _, r := range recorded(t, &sampleSetup{}) {
			if r.Version == 2 {
				withSettings++
			}
			switch {
			case r.Op == gungnir.TrackerOpDescribe:
				if r.Version != 1 || r.Target == nil || r.Target.Settings != nil {
					t.Errorf("describe: %+v", r)
				}
			case r.Comment == refusedVersionText:
			// A fault plan may give a target of its own, with no settings.
			case (r.Version == 2) != (len(r.Target.Settings) > 0):
				t.Errorf("%s: version %d, target %+v", r.Op, r.Version, r.Target)
			}
		}
		if withSettings < 10 {
			t.Errorf("%d requests of version 2", withSettings)
		}
	})
	t.Run("a seeded target without settings is asked in version 1", func(t *testing.T) {
		for _, r := range recorded(t, noSettingsSetup{plainSetup{&sampleSetup{}}}) {
			if r.Comment == refusedVersionText {
				continue
			}
			if r.Version != 1 {
				t.Errorf("%s: version %d", r.Op, r.Version)
			}
		}
	})
	t.Run("describe wants version 2 for settings", func(t *testing.T) {
		c := describeOf(t, cfgFor(10*time.Second, "-old"))
		if c.Status != Failed || !strings.Contains(c.Reason, "do not hold 2") {
			t.Fatalf("describe = %+v", c)
		}
	})
}

func TestNotSent(t *testing.T) {
	checkCases(t, "not-sent", []wantCase{
		{"passes", nil, nil, Passed, ""},
		{"an adapter that says nothing", nil, []string{"-break=not-sent"}, Failed, "not_sent"},
		{"an adapter that says it on the update alone", nil, []string{"-break=not-sent-on-read"}, Failed, "get: the answer holds no not_sent"},
		{"an adapter that keeps the change back", nil, []string{"-break=not-sent-unchanged"}, Failed, "not changed"},
		{"a setup that cannot provoke it", noFaultSetup{&sampleSetup{}}, nil, Skipped, "unsupported"},
		{"a setup that cannot inspect", uninspectableSetup{&sampleSetup{}}, nil, Skipped, "cannot inspect"},
		{"without the edit ability", nil, []string{"-deny=edit"}, Passed, ""},
		{"a move alone", nil, []string{"-deny=edit,comment"}, Passed, ""},
		{"a move alone that is kept back", nil, []string{"-deny=edit,comment", "-break=not-sent-unchanged"}, Failed, "not changed"},
	})
}

func TestStaleRead(t *testing.T) {
	checkCases(t, "stale-read", []wantCase{
		{"passes", nil, nil, Passed, ""},
		{"an adapter that says nothing", nil, []string{"-break=stale-read"}, Failed, "stale"},
		{"an adapter that answers another item", nil, []string{"-break=stale-read-item"}, Failed, "does not hold the item"},
		{"an adapter that answers an error", nil, []string{"-break=stale-read-error"}, Failed, "answers from the copy"},
		{"a setup that cannot provoke it", noFaultSetup{&sampleSetup{}}, nil, Skipped, "unsupported"},
	})
}
