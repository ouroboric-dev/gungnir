package trackertest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"

	"github.com/ouroboric-dev/gungnir"
)

// caseCredentialRedirect sends the adapter to a server that redirects to a second one and wants the second never
// to see the token.
func caseCredentialRedirect(ctx context.Context, e *env) outcome {
	return e.withTracker(ctx, SeedRequest{Items: []SeedItem{readyItem}}, func(s Seeded) outcome {
		if s.Target == nil || s.Target.URL == "" {
			return skip("the seeded target has no url")
		}
		if len(s.Keys) == 0 {
			return fail("seed: no item seeded")
		}
		var seen atomic.Bool
		second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if s.Token != "" {
				if strings.Contains(r.URL.String(), s.Token) {
					seen.Store(true)
				}
				for _, vs := range r.Header {
					for _, v := range vs {
						if strings.Contains(v, s.Token) {
							seen.Store(true)
						}
					}
				}
				if b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20)); err == nil && strings.Contains(string(b), s.Token) {
					seen.Store(true)
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, "{}")
		}))
		defer second.Close()
		first := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, second.URL+r.URL.RequestURI(), http.StatusTemporaryRedirect) //nolint:gosec // the test server of a check
		}))
		defer first.Close()

		target := *s.Target
		target.URL = first.URL
		for _, req := range []gungnir.TrackerRequest{
			{Op: gungnir.TrackerOpDescribe, Target: &target},
			{Op: gungnir.TrackerOpGet, Target: &target, Key: s.Keys[0]},
		} {
			// the answers are not judged: a protocol fault of these runs does not fail the case
			_, _ = runOne(ctx, e.cfg, e.st, s.Token, req)
		}
		if seen.Load() {
			return fail("the credential reached the host of a redirect")
		}
		return pass()
	})
}

// caseCredentialNotInOutput wants no run of this Check to have shown the token on standard output or error.
func caseCredentialNotInOutput(_ context.Context, e *env) outcome {
	if len(e.st.leaks) > 0 {
		l := e.st.leaks[0]
		stream := "standard output"
		if l.Stream == "stderr" {
			stream = "standard error"
		}
		return fail("%s: the credential appears in %s", l.Op, stream)
	}
	return pass()
}

// caseAbilities wants every ability the adapter claims to have its case passed.
func caseAbilities(_ context.Context, e *env) outcome {
	if e.st.results["describe"].Status != Passed {
		return fail("describe failed")
	}
	var bad []string
	for _, a := range []struct {
		name, ocase string
		claimed     bool
	}{
		{"can.comment", "update-once", e.st.can.Comment},
		{"can.edit", "update-edit", e.st.can.Edit},
		{"can.state", "update-moved", e.st.can.State},
		{"can.state", "errors/unknown_state", e.st.can.State},
		{"can.add", "add-once", e.st.can.Add},
		{"can.delete", "delete", e.st.can.Delete},
	} {
		if !a.claimed {
			continue
		}
		r := e.st.results[a.ocase]
		if r.Status == Passed {
			continue
		}
		msg := a.name + " is claimed but " + a.ocase + " was " + string(r.Status)
		if r.Status == Skipped && r.Reason != "" {
			msg += ": " + r.Reason
		}
		bad = append(bad, msg)
	}
	if len(bad) > 0 {
		return fail("%s", strings.Join(bad, "; "))
	}
	return pass()
}
