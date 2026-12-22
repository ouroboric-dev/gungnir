package trackertest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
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

type sampleSetup struct{ srv *httptest.Server }

func (s *sampleSetup) Seed(context.Context, SeedRequest) (Seeded, error) {
	s.srv = httptest.NewServer(http.NotFoundHandler())
	return Seeded{Target: &gungnir.TrackerTarget{URL: s.srv.URL}, Token: sampleToken}, nil
}

func (s *sampleSetup) Inspect(context.Context, string) (Inspection, error) {
	return Inspection{}, ErrUnsupported
}

func (s *sampleSetup) Fault(context.Context, FaultKind) (FaultPlan, error) {
	return FaultPlan{}, ErrUnsupported
}

func (s *sampleSetup) Cleanup(context.Context) error {
	if s.srv != nil {
		s.srv.Close()
		s.srv = nil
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

func TestAnswersThatBreakTheProtocol(t *testing.T) {
	for _, tc := range []struct{ arg, want string }{
		{"-answer=none", "no answer"},
		{"-answer=garbage", "does not parse"},
		{"-answer=schema", "does not match the protocol"},
		{"-answer=hang", "timed out after"},
		{"-break=describe", "versions"},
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
