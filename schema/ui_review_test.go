package schema

import (
	"strings"
	"testing"

	"github.com/ouroboric-dev/gungnir"
)

// reviewFinding is one finding of the review of the home screen of "Example Studio": what a person sees in the
// pictures at both widths, the change, and how to see that it is done.
const reviewFinding = `{"widths": [390, 1280], "mode": "light", "state": "",
  "seen": "The link Contact touches the button Book a session.",
  "change": "Put the link and the button in one ds-row with the gap 3.",
  "verify": "The link and the button are 8 pixels apart or more."}`

// reviewDoc is a review that holds the screen for that one finding.
const reviewDoc = `{"screen": "home", "decision": "hold",
"findings": [` + reviewFinding + `],
"keep": ["The heading Example Studio is the first thing a person reads."],
"notes": ["The specification fixes the words of the footer."]}`

// reviewPass is a review that passes the screen: it holds no finding.
const reviewPass = `{"screen": "home", "decision": "pass", "findings": [], "keep": ["The grid of galleries."]}`

func TestAReviewAnswerIsRead(t *testing.T) {
	r, err := Decode[UIReview](ContractUIReview, []byte(reviewDoc))
	if err != nil {
		t.Fatalf("Decode(review) = %v", err)
	}
	if r.Screen != "home" || r.Decision != ReviewHold || len(r.Findings) != 1 || len(r.Keep) != 1 || len(r.Notes) != 1 {
		t.Fatalf("review = %+v", r)
	}
	f := r.Findings[0]
	if len(f.Widths) != 2 || f.Widths[0] != 390 || f.Widths[1] != 1280 || f.Mode != ModeLight || f.State != "" ||
		!strings.HasPrefix(f.Seen, "The link") || !strings.HasPrefix(f.Change, "Put") || !strings.HasPrefix(f.Verify, "The link") {
		t.Errorf("finding = %+v", f)
	}
	if err := roundTrip[UIReview](t, ContractUIReview, []byte(reviewDoc)); err != nil {
		t.Errorf("the round trip of a hold: %v", err)
	}
	for name, doc := range map[string]string{
		"a pass":                         reviewPass,
		"a pass with no list":            `{"screen": "home", "decision": "pass"}`,
		"a finding of a state, in dark":  strings.Replace(strings.Replace(reviewDoc, `"state": ""`, `"state": "offline"`, 1), `"widths": [390, 1280], "mode": "light"`, `"widths": [390], "mode": "dark"`, 1),
		"a finding of the wide page":     strings.Replace(reviewDoc, `[390, 1280]`, `[1280]`, 1),
		"six findings":                   strings.Replace(reviewDoc, reviewFinding, strings.Repeat(reviewFinding+", ", 5)+reviewFinding, 1),
		"a review that could not be run": `{"blocked": {"reason": "No picture was attached."}}`,
	} {
		if _, err := Decode[UIReview](ContractUIReview, []byte(doc)); err != nil {
			t.Errorf("%s is refused: %v", name, err)
		}
	}
}

// A hold sends the screen back to its session, so it says what a person sees, what to change and how to see that
// it is done; a pass sends nothing back. A document that breaks one of these is refused when it is read.
func TestAHoldNamesWhatIsSeen(t *testing.T) {
	for name, c := range map[string]struct{ old, new, want string }{
		"a hold with no finding":    {`"findings": [` + reviewFinding + `]`, `"findings": []`, "a hold names at least one finding"},
		"a hold with no list":       {`"findings": [` + reviewFinding + `],`, ``, "a hold names at least one finding"},
		"a pass with a finding":     {`"decision": "hold"`, `"decision": "pass"`, "a pass holds no finding"},
		"seven findings":            {reviewFinding, strings.Repeat(reviewFinding+", ", 6) + reviewFinding, "/findings"},
		"an unknown width":          {`[390, 1280]`, `[390, 768]`, "/findings/0/widths/1"},
		"a width twice":             {`[390, 1280]`, `[390, 390]`, "/findings/0/widths"},
		"three widths":              {`[390, 1280]`, `[390, 1280, 390]`, "/findings/0/widths"},
		"no width":                  {`[390, 1280]`, `[]`, "/findings/0/widths"},
		"a width in words":          {`[390, 1280]`, `["390"]`, "/findings/0/widths/0"},
		"an unknown mode":           {`"mode": "light"`, `"mode": "sepia"`, "/findings/0/mode"},
		"no mode":                   {`"mode": "light", `, ``, "mode"},
		"no state":                  {`"state": "",`, ``, "state"},
		"a state that is a path":    {`"state": ""`, `"state": "../offline"`, "/findings/0/state"},
		"an empty seen":             {`"seen": "The link Contact touches the button Book a session."`, `"seen": ""`, "/findings/0/seen"},
		"a blank seen":              {`"seen": "The link Contact touches the button Book a session."`, `"seen": " \n"`, "/findings/0/seen"},
		"no seen":                   {`"seen": "The link Contact touches the button Book a session.",`, ``, "seen"},
		"an empty change":           {`"change": "Put the link and the button in one ds-row with the gap 3."`, `"change": ""`, "/findings/0/change"},
		"an empty verify":           {`"verify": "The link and the button are 8 pixels apart or more."`, `"verify": ""`, "/findings/0/verify"},
		"no verify":                 {`,` + "\n" + `  "verify": "The link and the button are 8 pixels apart or more."`, ``, "verify"},
		"an unknown decision":       {`"decision": "hold"`, `"decision": "maybe"`, "/decision"},
		"no decision":               {`"decision": "hold",`, ``, "decision"},
		"no screen":                 {`"screen": "home", `, ``, "screen"},
		"a screen that is a path":   {`"screen": "home"`, `"screen": "../home"`, "/screen"},
		"an empty sentence to keep": {`"keep": ["The heading Example Studio is the first thing a person reads."]`, `"keep": [""]`, "/keep/0"},
		"notes as one string":       {`"notes": ["The specification fixes the words of the footer."]`, `"notes": "The footer."`, "/notes"},
		"a field nobody named":      {`"screen": "home"`, `"screen": "home", "score": 7`, "score"},
		"a finding's severity":      {`"mode": "light"`, `"mode": "light", "severity": "major"`, "/findings/0"},
	} {
		doc := strings.Replace(reviewDoc, c.old, c.new, 1)
		if doc == reviewDoc {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Decode[UIReview](ContractUIReview, []byte(doc)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Decode() = %v, want an error naming %q", name, err, c.want)
		}
	}
}

// Odin and a test build a review in Go, with no document for the JSON Schema to read: Check holds every rule itself.
func TestTheReviewCheckHoldsEveryRule(t *testing.T) {
	finding := UIReviewFinding{Widths: []int{390}, Mode: ModeLight, Seen: "The text touches the side of the window.",
		Change: "Put the text in the ds-page.", Verify: "The text is 12 pixels from the side or more."}
	hold := func(change func(*UIReviewFinding)) *UIReview {
		f := finding
		f.Widths = append([]int(nil), finding.Widths...)
		change(&f)
		return &UIReview{Screen: "home", Decision: ReviewHold, Findings: []UIReviewFinding{f}}
	}
	seven := &UIReview{Screen: "home", Decision: ReviewHold}
	for range MaxReviewFindings + 1 {
		seven.Findings = append(seven.Findings, finding)
	}
	for name, c := range map[string]struct {
		review *UIReview
		want   string
	}{
		"a hold with no finding":  {&UIReview{Screen: "home", Decision: ReviewHold}, "/findings: a hold names at least one finding"},
		"a pass with a finding":   {&UIReview{Screen: "home", Decision: ReviewPass, Findings: []UIReviewFinding{finding}}, "/findings: a pass holds no finding"},
		"seven findings":          {seven, "/findings: a review holds at most 6 findings, and this one holds 7"},
		"an unknown decision":     {&UIReview{Screen: "home", Decision: "maybe"}, "/decision: maybe is not pass or hold"},
		"no screen":               {&UIReview{Decision: ReviewPass}, "/screen: the review names no screen"},
		"an unknown width":        {hold(func(f *UIReviewFinding) { f.Widths = []int{768} }), "/findings/0/widths/0: 768 is not a width of the pictures (390 or 1280)"},
		"a width twice":           {hold(func(f *UIReviewFinding) { f.Widths = []int{390, 390} }), "/findings/0/widths/1: the width 390 is named twice"},
		"no width":                {hold(func(f *UIReviewFinding) { f.Widths = nil }), "/findings/0/widths: a finding names the width it is seen at: 390, 1280 or both"},
		"an unknown mode":         {hold(func(f *UIReviewFinding) { f.Mode = "sepia" }), "/findings/0/mode: sepia is not light or dark"},
		"an empty seen":           {hold(func(f *UIReviewFinding) { f.Seen = "" }), "/findings/0/seen: a finding says what a person sees in the picture"},
		"a blank change":          {hold(func(f *UIReviewFinding) { f.Change = " \t" }), "/findings/0/change: a finding says what to change"},
		"an empty verify":         {hold(func(f *UIReviewFinding) { f.Verify = "" }), "/findings/0/verify: a finding says how to see that the change is done"},
		"a state that is no name": {hold(func(f *UIReviewFinding) { f.State = "Off line" }), "/findings/0/state: Off line is not a state id"},
	} {
		err := c.review.Check()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: Check() = %v, want %q", name, err, c.want)
		}
	}
	// Every problem is listed, so one answer of the session can fix them all.
	two := hold(func(f *UIReviewFinding) { f.Seen, f.Mode = "", "sepia" })
	if err := two.Check(); err == nil || !strings.Contains(err.Error(), "/findings/0/seen") || !strings.Contains(err.Error(), "/findings/0/mode") {
		t.Errorf("two problems: Check() = %v, want both named", err)
	}
	for name, r := range map[string]*UIReview{
		"a hold":            hold(func(*UIReviewFinding) {}),
		"a hold of a state": hold(func(f *UIReviewFinding) { f.State, f.Mode, f.Widths = "offline", ModeDark, []int{390, 1280} }),
		"a pass":            {Screen: "home", Decision: ReviewPass, Keep: []string{"The grid."}},
		"a blocked review":  {Blocked: &gungnir.Blocked{Reason: "No picture was attached."}},
	} {
		if err := r.Check(); err != nil {
			t.Errorf("%s: Check() = %v", name, err)
		}
	}
}
