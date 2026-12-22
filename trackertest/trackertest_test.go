package trackertest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ouroboric-dev/gungnir"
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
	out.Target = &gungnir.TrackerTarget{URL: s.tr.srv.URL, Scope: "sample"}
	out.Token = sampleToken
	return out, nil
}

func (s *sampleSetup) Inspect(context.Context, string) (Inspection, error) {
	return Inspection{}, ErrUnsupported
}

func (s *sampleSetup) Fault(context.Context, FaultKind) (FaultPlan, error) {
	return FaultPlan{}, ErrUnsupported
}

func (s *sampleSetup) Cleanup(context.Context) error {
	if s.tr != nil {
		s.tr.srv.Close()
		s.tr = nil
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
	want := []string{"describe", "required-fields", "list-pages", "errors/not_found"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("cases %v, want %v", names, want)
	}
}

func TestBrokenAdapterFailsItsCase(t *testing.T) {
	for _, tc := range []struct{ brk, caseName, word string }{
		{"describe", "describe", "versions"},
		{"required-fields", "required-fields", "title is empty"},
		{"list-pages", "list-pages", "missing"},
		{"errors/not_found", "errors/not_found", "want error kind not_found, got unreachable"},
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
	if c.Status != Failed || time.Since(start) > 5*time.Second {
		t.Errorf("hang: %+v after %s", c, time.Since(start))
	}
}
