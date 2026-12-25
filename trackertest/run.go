package trackertest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"time"

	"github.com/ouroboric-dev/gungnir"
	"github.com/ouroboric-dev/gungnir/schema"
)

const maxLimit = 60 * time.Second

// limit returns d when 0 < d <= 60s, else 60s.
func limit(d time.Duration) time.Duration {
	if d > 0 && d <= maxLimit {
		return d
	}
	return maxLimit
}

// leak says that the token showed in a stream of the answer to an op.
type leak struct {
	Op     gungnir.TrackerOp
	Stream string
}

// state is what the runs of one Check keep for later cases.
type state struct {
	leaks []leak
	can   *gungnir.TrackerCan
	// versions is what describe listed.
	versions []int
	seq      int // the ids handed out by newID

	mapped []string // every distinct state word Seed returned so far, in the order first seen

	results map[string]CaseResult // the outcome of each case run so far
}

// protocolError is an answer that parses but does not match the schema; ans holds what it parsed to, so that a
// case on the fields of an item can name the field the schema refused.
type protocolError struct {
	err error
	ans gungnir.TrackerAnswer
}

func (p *protocolError) Error() string { return p.err.Error() }
func (p *protocolError) Unwrap() error { return p.err }

// runOne runs the adapter once with one request and returns the judged answer. The error text is the reason,
// prefixed with the op. It never holds the token. The request is of version 2 when its target holds settings, and of
// version 1 otherwise; a describe is of version 1 and goes without them. The answer must be of the request's version.
func runOne(ctx context.Context, cfg Config, st *state, token string, req gungnir.TrackerRequest) (gungnir.TrackerAnswer, error) {
	req.Version = gungnir.TrackerProtocolVersion
	if req.Target != nil && len(req.Target.Settings) > 0 {
		if req.Op == gungnir.TrackerOpDescribe {
			t := *req.Target
			t.Settings = nil
			req.Target = &t
		} else {
			req.Version = gungnir.TrackerProtocolVersionSettings
		}
	}
	return runRequest(ctx, cfg, st, token, req, req.Version)
}

// runRequest sends req as it is, but for mapped_states, and wants an answer of version want.
func runRequest(ctx context.Context, cfg Config, st *state, token string, req gungnir.TrackerRequest, want int) (gungnir.TrackerAnswer, error) {
	var zero gungnir.TrackerAnswer
	req.MappedStates = slices.Clone(st.mapped)
	in, err := json.Marshal(req)
	if err != nil {
		return zero, fmt.Errorf("%s: request: %w", req.Op, err)
	}
	lim := limit(cfg.Timeout)
	rctx, cancel := context.WithTimeout(ctx, lim)
	defer cancel()

	cmd := exec.CommandContext(rctx, cfg.Program, cfg.Args...) //nolint:gosec // the adapter under test
	cmd.Env = append(append([]string{}, cfg.Env...), TokenEnv+"="+token)
	cmd.Stdin = bytes.NewReader(in)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()

	if token != "" {
		if bytes.Contains(stdout.Bytes(), []byte(token)) {
			st.leaks = append(st.leaks, leak{req.Op, "stdout"})
		}
		if bytes.Contains(stderr.Bytes(), []byte(token)) {
			st.leaks = append(st.leaks, leak{req.Op, "stderr"})
		}
	}

	if rctx.Err() != nil {
		if ctx.Err() != nil {
			return zero, fmt.Errorf("%s: %w", req.Op, ctx.Err())
		}
		return zero, fmt.Errorf("%s: timed out after %s", req.Op, lim)
	}
	out := bytes.TrimSpace(stdout.Bytes())
	if len(out) == 0 {
		if runErr != nil {
			return zero, fmt.Errorf("%s: no answer (%w)", req.Op, runErr)
		}
		return zero, fmt.Errorf("%s: no answer", req.Op)
	}
	if !json.Valid(out) {
		return zero, fmt.Errorf("%s: the answer does not parse as one JSON document", req.Op)
	}
	var schemaErr error
	if err := schema.ValidateTrackerAnswer(out); err != nil {
		var ve *schema.ValidationError
		if errors.As(err, &ve) && len(ve.Errors) > 0 {
			schemaErr = fmt.Errorf("%s: does not match the protocol: %s", req.Op, ve.Errors[0])
		} else {
			schemaErr = fmt.Errorf("%s: does not match the protocol: %w", req.Op, err)
		}
	}
	var ans gungnir.TrackerAnswer
	if err := json.Unmarshal(out, &ans); err != nil {
		return zero, fmt.Errorf("%s: the answer does not parse: %w", req.Op, err)
	}
	if ans.Op != req.Op {
		return zero, fmt.Errorf("%s: answer op %s, want %s", req.Op, ans.Op, req.Op)
	}
	if ans.Version != want {
		return zero, fmt.Errorf("%s: answer version %d, want %d", req.Op, ans.Version, want)
	}
	if schemaErr != nil {
		return zero, &protocolError{err: schemaErr, ans: ans}
	}
	return ans, nil
}

// newID returns an id for an update or an add, unique in this run.
func (st *state) newID(caseName string) string {
	st.seq++
	return fmt.Sprintf("trackertest-%s-%d", caseName, st.seq)
}

// addMapped holds each word not held yet; an empty word is not held.
func (st *state) addMapped(words []string) {
	for _, w := range words {
		if w != "" && !slices.Contains(st.mapped, w) {
			st.mapped = append(st.mapped, w)
		}
	}
}
