// Command adapter is a sample tracker adapter for the tests of package trackertest.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ouroboric-dev/gungnir"
)

var brokenRedirect bool

// denied holds the abilities -deny claims false and refuses.
var denied []string

// copyNotSent and copyStale are what the sample tracker said about the adapter's copy in this run.
var copyNotSent, copyStale bool

// copyNews reads the two words of the sample tracker about the copy from each of its answers.
type copyNews struct{}

func (copyNews) RoundTrip(r *http.Request) (*http.Response, error) {
	resp, err := http.DefaultTransport.RoundTrip(r)
	if err == nil {
		copyNotSent = copyNotSent || resp.Header.Get("Sample-Not-Sent") != ""
		copyStale = copyStale || resp.Header.Get("Sample-Stale") != ""
	}
	return resp, err
}

// client drops the Authorization header when it follows a redirect; -break=credential-redirect keeps it.
var client = &http.Client{Transport: copyNews{}, CheckRedirect: func(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("too many redirects")
	}
	if brokenRedirect {
		req.Header.Set("Authorization", via[0].Header.Get("Authorization"))
	} else {
		req.Header.Del("Authorization")
	}
	return nil
}}

func main() {
	brk := flag.String("break", "", "the case to break")
	answer := flag.String("answer", "", "none, garbage, schema, hang or env")
	deny := flag.String("deny", "", "abilities to claim false and refuse, comma separated: comment, edit, state, add or delete")
	denyBroken := flag.String("deny-broken", "", "an ability to claim false and still do")
	record := flag.String("record", "", "a file to append each request to as one line")
	own := flag.Bool("own-request", false, "decode the request into a type without mapped_states")
	old := flag.Bool("old", false, "speak version 1 of the protocol alone")
	flag.Parse()
	abilities := []string{"comment", "edit", "state", "add", "delete"}
	if *deny != "" {
		denied = strings.Split(*deny, ",")
	}
	for _, v := range append(slices.Clone(denied), *denyBroken) {
		if v != "" && !slices.Contains(abilities, v) {
			fmt.Fprintf(os.Stderr, "unknown ability %q, want one of %s\n", v, strings.Join(abilities, ", "))
			os.Exit(1)
		}
	}
	brokenRedirect = *brk == "credential-redirect"

	in, err := io.ReadAll(os.Stdin)
	if err != nil {
		fmt.Fprintln(os.Stderr, "bad request:", err)
		os.Exit(1)
	}
	if *record != "" {
		f, err := os.OpenFile(*record, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			fmt.Fprintln(os.Stderr, "record:", err)
			os.Exit(1)
		}
		_, err = f.Write(append(bytes.TrimSpace(in), '\n'))
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "record:", err)
			os.Exit(1)
		}
	}
	var req gungnir.TrackerRequest
	if *own {
		var o ownRequest
		if err := json.Unmarshal(in, &o); err != nil {
			fmt.Fprintln(os.Stderr, "bad request:", err)
			os.Exit(1)
		}
		req = gungnir.TrackerRequest{
			Version: o.Version, Op: o.Op, Key: o.Key, States: o.States, ID: o.ID, Comment: o.Comment,
			Title: o.Title, Body: o.Body, State: o.State, Expected: o.Expected, Labels: o.Labels,
			DependsOn: o.DependsOn, Type: o.Type, Parent: o.Parent, Target: o.Target,
		}
	} else if err := json.NewDecoder(bytes.NewReader(in)).Decode(&req); err != nil {
		fmt.Fprintln(os.Stderr, "bad request:", err)
		os.Exit(1)
	}
	switch *answer {
	case "none":
		return
	case "garbage":
		fmt.Print("not json")
		return
	case "schema":
		fmt.Printf(`{"version":1,"op":%q,"surprise":true}`, string(req.Op))
		return
	case "hang":
		time.Sleep(10 * time.Minute)
		return
	}
	versions := []int{1, 2}
	if *old {
		versions = []int{1}
	}
	if *brk == "describe" {
		versions = []int{2}
	}
	var ans any
	if why := refuse(req, *old, *brk); why != "" {
		// A refusal has the version of its request, or version 1 when the adapter does not speak that one.
		version := 1
		if slices.Contains(versions, req.Version) || *brk == "version-echoed" {
			version = req.Version
		}
		if *brk == "refused-writes" && req.Op == gungnir.TrackerOpUpdate {
			updateOp(req, "") // does what it is about to refuse
		}
		write(gungnir.TrackerAnswer{Version: version, Op: req.Op, Error: &gungnir.TrackerError{
			Kind: gungnir.TrackerErrorInvalid, Message: why,
		}})
		return
	}
	moveAlone := slices.Contains(denied, "edit") && slices.Contains(denied, "comment")
	if *brk == "not-sent-unchanged" && req.Op == gungnir.TrackerOpUpdate &&
		(req.Title == "trackertest not sent" || (moveAlone && req.State != "")) {
		write(gungnir.TrackerAnswer{Version: req.Version, Op: req.Op, NotSent: "not sent"})
		return
	}
	switch req.Op {
	case gungnir.TrackerOpDescribe:
		tracker := "sample"
		if *answer == "env" {
			tracker = envNames()
		}
		can := gungnir.TrackerCan{Comment: true, Edit: true, State: true, Add: true, Delete: true}
		for _, a := range append(slices.Clone(denied), *denyBroken) {
			switch a {
			case "comment":
				can.Comment = false
			case "edit":
				can.Edit = false
			case "state":
				can.State = false
			case "add":
				can.Add = false
			case "delete":
				can.Delete = false
			}
		}
		ans = map[string]any{
			"version": 1, "op": req.Op, "versions": versions, "tracker": tracker,
			"fields": []string{}, "can": can,
			"public": "unknown",
		}
	case gungnir.TrackerOpGet, gungnir.TrackerOpList:
		ans = readOp(req, *brk)
	case gungnir.TrackerOpUpdate:
		ans = updateOp(req, *brk)
	case gungnir.TrackerOpAdd:
		ans = addOp(req, *brk)
	case gungnir.TrackerOpDelete:
		ans = deleteOp(req, *brk)
	default:
		ans = gungnir.TrackerAnswer{Version: 1, Op: req.Op, Error: &gungnir.TrackerError{
			Kind: gungnir.TrackerErrorUnsupported, Message: "not supported",
		}}
	}
	if a, ok := ans.(gungnir.TrackerAnswer); ok && req.Version == 2 && !*old {
		a = withNews(a, *brk)
		if copyStale && a.Op == gungnir.TrackerOpGet && a.Item != nil {
			switch *brk {
			case "stale-read-item":
				a.Item.Key += "-other"
			case "stale-read-error":
				a = errAnswer(a.Op, gungnir.TrackerErrorUnreachable, "no copy to read")
				a.Version = 2
			}
		}
		ans = a
	}
	write(ans)
}

func write(ans any) {
	if err := json.NewEncoder(os.Stdout).Encode(ans); err != nil {
		os.Exit(1)
	}
}

// refuse says why the adapter does not take the request's version or settings, or "". It takes one setting, copy,
// with the value kept.
func refuse(req gungnir.TrackerRequest, old bool, brk string) string {
	if brk != "version-refused" && req.Version != 1 && (old || req.Version != 2 || req.Op == gungnir.TrackerOpDescribe) {
		return "a version this adapter does not speak"
	}
	if req.Version != 2 || req.Target == nil || brk == "settings-refused" {
		return ""
	}
	for name, value := range req.Target.Settings {
		if name != "copy" || value != "kept" {
			return "a setting this adapter does not take"
		}
	}
	return ""
}

// withNews makes a an answer of version 2, with what the sample tracker said about the copy.
func withNews(a gungnir.TrackerAnswer, brk string) gungnir.TrackerAnswer {
	a.Version = 2
	read := a.Op == gungnir.TrackerOpGet || a.Op == gungnir.TrackerOpList
	if copyNotSent && brk != "not-sent" && (brk != "not-sent-on-read" || !read) {
		a.NotSent = "the sample tracker did not take the copy"
	}
	if copyStale && read && a.Error == nil && brk != "stale-read" {
		a.Stale = "the sample tracker gave no new copy"
	}
	return a
}

// ownRequest is a request type of an adapter that does not know mapped_states: every field of
// gungnir.TrackerRequest but that one, with the same tags.
type ownRequest struct {
	Version   int                    `json:"version"`
	Op        gungnir.TrackerOp      `json:"op"`
	Key       string                 `json:"key,omitempty"`
	States    []string               `json:"states,omitempty"`
	ID        string                 `json:"id,omitempty"`
	Comment   string                 `json:"comment,omitempty"`
	Title     string                 `json:"title,omitempty"`
	Body      *string                `json:"body,omitempty"`
	State     string                 `json:"state,omitempty"`
	Expected  string                 `json:"expected,omitempty"`
	Labels    []string               `json:"labels,omitempty"`
	DependsOn []string               `json:"depends_on,omitempty"`
	Type      string                 `json:"type,omitempty"`
	Parent    string                 `json:"parent,omitempty"`
	Target    *gungnir.TrackerTarget `json:"target,omitempty"`
}

func envNames() string {
	var names []string
	for _, kv := range os.Environ() {
		names = append(names, strings.SplitN(kv, "=", 2)[0])
	}
	sort.Strings(names)
	return strings.Join(names, ",")
}

// wireItem is an item as the sample tracker answers it.
type wireItem struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Body  string `json:"body"`
	State string `json:"state"`
}

func (w wireItem) item(brk string) gungnir.TrackerWireItem {
	title := w.Title
	if brk == "required-fields" {
		title = ""
	}
	return gungnir.TrackerWireItem{Ref: "sample:" + w.Key, Key: w.Key, Title: title, Body: w.Body, State: w.State}
}

func errAnswer(op gungnir.TrackerOp, kind gungnir.TrackerErrorKind, msg string) gungnir.TrackerAnswer {
	return gungnir.TrackerAnswer{Version: 1, Op: op, Error: &gungnir.TrackerError{Kind: kind, Message: msg}}
}

// readOp answers get and list from the sample tracker.
func readOp(req gungnir.TrackerRequest, brk string) gungnir.TrackerAnswer {
	if req.Target == nil || req.Target.URL == "" {
		return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "no target url")
	}
	base := req.Target.URL
	token := os.Getenv("YGG_TRACKER_TOKEN")
	if req.Op == gungnir.TrackerOpGet {
		var w wireItem
		if err := fetch(base+"/items/"+url.PathEscape(req.Key), token, &w); err != nil {
			return errAnswer(req.Op, errKind(err, brk), err.Error())
		}
		if brk == "credential-not-in-output" {
			fmt.Fprintln(os.Stderr, "token: "+token)
		}
		it := w.item(brk)
		if brk == "read-after-write" && strings.HasPrefix(it.Title, "trackertest") {
			it.Title += " (stale)" // the adapter answers an item it wrote with the title of an older read
		}
		return gungnir.TrackerAnswer{Version: 1, Op: req.Op, Item: &it}
	}
	items := []gungnir.TrackerWireItem{}
	for _, state := range req.States {
		for page := 1; page != 0; {
			var out struct {
				Items []wireItem `json:"items"`
				Next  int        `json:"next"`
			}
			u := base + "/items?state=" + url.QueryEscape(state) + "&page=" + strconv.Itoa(page)
			if err := fetch(u, token, &out); err != nil {
				return errAnswer(req.Op, errKind(err, brk), err.Error())
			}
			for _, w := range out.Items {
				items = append(items, w.item(brk))
			}
			page = out.Next
			if brk == "list-pages" {
				page = 0
			}
		}
	}
	return gungnir.TrackerAnswer{Version: 1, Op: req.Op, Items: items}
}

// addOp posts the request's id, title, body and state and answers the item.
func addOp(req gungnir.TrackerRequest, brk string) gungnir.TrackerAnswer {
	if req.Target == nil || req.Target.URL == "" {
		return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "no target url")
	}
	if slices.Contains(denied, "add") {
		return errAnswer(req.Op, gungnir.TrackerErrorUnsupported, "the adapter does not add")
	}
	token := os.Getenv("YGG_TRACKER_TOKEN")
	id := req.ID
	if brk == "add-once" {
		id = strconv.FormatInt(rand.Int64(), 36)
	}
	body := ""
	if req.Body != nil {
		body = *req.Body
	}
	if brk == "hostile-body" {
		body = strings.Map(func(r rune) rune {
			if r < 0x20 && r != '\n' {
				return -1
			}
			return r
		}, body)
	}
	var w wireItem
	err := send(req.Target.URL+"/items", token, map[string]string{
		"id": id, "title": req.Title, "body": body, "state": req.State,
	}, &w)
	if err != nil {
		return errAnswer(req.Op, errKind(err, brk), err.Error())
	}
	it := w.item(brk)
	return gungnir.TrackerAnswer{Version: 1, Op: req.Op, Item: &it}
}

// updateOp posts the move when the request has a state, then the edit of title or body, and then the comment with the request's id when it has one.
func updateOp(req gungnir.TrackerRequest, brk string) gungnir.TrackerAnswer {
	if req.Target == nil || req.Target.URL == "" {
		return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "no target url")
	}
	if (slices.Contains(denied, "state") && req.State != "") || (slices.Contains(denied, "edit") && (req.Title != "" || req.Body != nil)) ||
		(slices.Contains(denied, "comment") && req.Comment != "") {
		return errAnswer(req.Op, gungnir.TrackerErrorUnsupported, "the adapter does not do this part of update")
	}
	base := req.Target.URL + "/items/" + url.PathEscape(req.Key)
	token := os.Getenv("YGG_TRACKER_TOKEN")
	id := req.ID
	if brk == "update-once" {
		id = strconv.FormatInt(rand.Int64(), 36)
	}
	if brk == "abilities" {
		return gungnir.TrackerAnswer{Version: 1, Op: req.Op} // claims the comment, posts nothing
	}
	var err error
	if req.State != "" {
		expected := req.Expected
		if brk == "update-moved" {
			var w wireItem
			if err = fetch(base, token, &w); err == nil {
				expected = w.State
			}
		}
		if err == nil {
			err = send(base+"/move", token, map[string]string{"to": req.State, "expected": expected}, nil)
		}
	}
	if err == nil && (req.Title != "" || req.Body != nil) {
		edit := map[string]*string{}
		if req.Title != "" {
			title := req.Title
			edit["title"] = &title
		}
		if req.Body != nil && brk != "update-edit" {
			edit["body"] = req.Body
		}
		err = send(base+"/edit", token, edit, nil)
	}
	if err == nil && req.Comment != "" {
		err = send(base+"/comments", token, map[string]string{"id": id, "text": req.Comment}, nil)
	}
	if brk == "write-refused" {
		err = nil
	}
	if err == nil {
		return gungnir.TrackerAnswer{Version: 1, Op: req.Op}
	}
	var ue updateRefusedError
	if errors.As(err, &ue) {
		kind, states := gungnir.TrackerErrorUnknownState, ue.states
		if ue.kind == string(gungnir.TrackerErrorTransitionRefused) {
			kind, states = gungnir.TrackerErrorTransitionRefused, nil
		}
		switch brk {
		case "errors/unknown_state":
			if kind == gungnir.TrackerErrorUnknownState {
				kind, states = gungnir.TrackerErrorTransitionRefused, nil
			}
		case "errors/transition_refused":
			if kind == gungnir.TrackerErrorTransitionRefused {
				kind = gungnir.TrackerErrorUnknownState
			}
		}
		msg := ue.message
		if msg == "" {
			msg = "the tracker refuses this move"
		}
		a := errAnswer(req.Op, kind, msg)
		a.Error.States = states
		return a
	}
	var ce conflictError
	if errors.As(err, &ce) {
		a := errAnswer(req.Op, gungnir.TrackerErrorMoved, "the item is not in the expected state")
		a.Error.State = ce.state
		return a
	}
	return errAnswer(req.Op, errKind(err, brk), err.Error())
}

// deleteOp sends the delete of the request's key; -break=delete answers success and sends nothing.
func deleteOp(req gungnir.TrackerRequest, brk string) gungnir.TrackerAnswer {
	if req.Target == nil || req.Target.URL == "" {
		return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "no target url")
	}
	if slices.Contains(denied, "delete") {
		return errAnswer(req.Op, gungnir.TrackerErrorUnsupported, "the adapter does not delete")
	}
	switch brk {
	case "delete-unsupported":
		return errAnswer(req.Op, gungnir.TrackerErrorUnsupported, "the credential may not delete")
	case "delete-invalid":
		return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "bad delete")
	}
	if brk != "delete" {
		rq, err := http.NewRequest(http.MethodDelete, req.Target.URL+"/items/"+url.PathEscape(req.Key), nil)
		if err != nil {
			return errAnswer(req.Op, gungnir.TrackerErrorInvalid, "bad request url")
		}
		rq.Header.Set("Authorization", "Bearer "+os.Getenv("YGG_TRACKER_TOKEN"))
		resp, err := client.Do(rq)
		if err != nil {
			return errAnswer(req.Op, errKind(connError{errors.New("tracker unreachable")}, brk), "tracker unreachable")
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode < 200 || resp.StatusCode > 299 {
			err := statusError(resp.StatusCode)
			return errAnswer(req.Op, errKind(err, brk), err.Error())
		}
	}
	if brk == "delete-unsupported-removes" {
		return errAnswer(req.Op, gungnir.TrackerErrorUnsupported, "the credential may not delete")
	}
	return gungnir.TrackerAnswer{Version: 1, Op: req.Op}
}

// conflictError is a 409 of the sample tracker; state is the state the item is in.
type conflictError struct{ state string }

func (e conflictError) Error() string { return "tracker answered status 409" }

// updateRefusedError is a 422 of the sample tracker: kind is its unknown_state or transition_refused.
type updateRefusedError struct {
	kind, message string
	states        []string
}

func (e updateRefusedError) Error() string { return "tracker answered status 422" }

// send posts a JSON body with the bearer token. The token never shows in an error.
func send(u, token string, body, v any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return errors.New("bad request body")
	}
	rq, err := http.NewRequest(http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return errors.New("bad request url")
	}
	rq.Header.Set("Authorization", "Bearer "+token)
	rq.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(rq)
	if err != nil {
		return connError{errors.New("tracker unreachable")}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusConflict {
		var c struct {
			State string `json:"state"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&c)
		return conflictError{c.State}
	}
	if resp.StatusCode == http.StatusUnprocessableEntity {
		var u struct {
			Error   string   `json:"error"`
			Message string   `json:"message"`
			States  []string `json:"states"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&u)
		if u.Error == "unknown_state" || u.Error == "transition_refused" {
			return updateRefusedError{u.Error, u.Message, u.States}
		}
		return statusError(resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(resp.StatusCode)
	}
	if v == nil {
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v); err != nil {
		return errors.New("tracker answer does not parse")
	}
	return nil
}

type statusError int

func (e statusError) Error() string { return "tracker answered status " + strconv.Itoa(int(e)) }

type connError struct{ error }

func errKind(err error, brk string) gungnir.TrackerErrorKind {
	var se statusError
	switch {
	case errors.As(err, &se):
		switch int(se) {
		case http.StatusUnauthorized:
			if brk == "errors/credential_refused" {
				return gungnir.TrackerErrorInvalid
			}
			return gungnir.TrackerErrorCredentialRefused
		case http.StatusNotFound:
			if brk == "errors/not_found" {
				return gungnir.TrackerErrorUnreachable
			}
			return gungnir.TrackerErrorNotFound
		case http.StatusTooManyRequests:
			if brk == "errors/rate_limited" {
				return gungnir.TrackerErrorUnreachable
			}
			return gungnir.TrackerErrorRateLimited
		}
		return gungnir.TrackerErrorInvalid
	case errors.As(err, &connError{}):
		if brk == "errors/unreachable" {
			return gungnir.TrackerErrorNotFound
		}
		return gungnir.TrackerErrorUnreachable
	}
	return gungnir.TrackerErrorInvalid
}

// fetch gets one URL with the bearer token and decodes the JSON answer into v. The token never shows in an error.
func fetch(u, token string, v any) error {
	rq, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return errors.New("bad request url")
	}
	rq.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(rq)
	if err != nil {
		return connError{errors.New("tracker unreachable")}
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return statusError(resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(v); err != nil {
		return errors.New("tracker answer does not parse")
	}
	return nil
}
