package trackertest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/ouroboric-dev/gungnir"
)

const samplePageSize = 20

var sampleStates = map[gungnir.TrackerStage]string{
	gungnir.TrackerStageTriage:  "Triage",
	gungnir.TrackerStageReady:   "Ready",
	gungnir.TrackerStageActive:  "Doing",
	gungnir.TrackerStageReview:  "Review",
	gungnir.TrackerStageDone:    "Done",
	gungnir.TrackerStageDropped: "Dropped",
}

type sampleItem struct {
	Key      string   `json:"key"`
	Title    string   `json:"title"`
	Body     string   `json:"body"`
	State    string   `json:"state"`
	Comments []string `json:"comments"`
	Labels   []string `json:"labels,omitempty"`
	ids      map[string]bool
}

// sampleTracker is an in-memory tracker behind an HTTP server on 127.0.0.1.
type sampleTracker struct {
	srv   *httptest.Server
	token string

	limited      atomic.Bool // every request answers 429
	writeRefused atomic.Bool // every POST and DELETE answers 403

	transitionRefused atomic.Bool // every move answers 422 transition_refused

	notSent atomic.Bool // every answer tells the adapter that its copy holds a change that was not sent
	stale   atomic.Bool // every answer tells the adapter that its copy could not be brought up to date

	mu    sync.Mutex
	items []*sampleItem     // in key order: items[n-1] is ITEM-n
	made  map[string]string // the key of the item made for a create id
	wipe  bool              // a delete removes every item
	next  int               // the number of the last key given, so a deleted key is never given again
}

func newSampleTracker(token string) *sampleTracker {
	t := &sampleTracker{token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /items", t.handleCreate)
	mux.HandleFunc("GET /items/{key}", t.handleGet)
	mux.HandleFunc("GET /items", t.handleList)
	mux.HandleFunc("POST /items/{key}/comments", t.handleComment)
	mux.HandleFunc("POST /items/{key}/move", t.handleMove)
	mux.HandleFunc("POST /items/{key}/edit", t.handleEdit)
	mux.HandleFunc("DELETE /items/{key}", t.handleDelete)
	t.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t.limited.Load() {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+t.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && t.writeRefused.Load() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if t.notSent.Load() {
			w.Header().Set("Sample-Not-Sent", "1")
		}
		if t.stale.Load() {
			w.Header().Set("Sample-Stale", "1")
		}
		mux.ServeHTTP(w, r)
	}))
	return t
}

func (t *sampleTracker) add(title, body, state string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.next++
	key := fmt.Sprintf("ITEM-%d", t.next)
	t.items = append(t.items, &sampleItem{Key: key, Title: title, Body: body, State: state})
	return key
}

func (t *sampleTracker) count(state string) int {
	t.mu.Lock()
	defer t.mu.Unlock()
	n := 0
	for _, it := range t.items {
		if it.State == state {
			n++
		}
	}
	return n
}

func (t *sampleTracker) handleGet(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	t.mu.Lock()
	var found *sampleItem
	for _, it := range t.items {
		if it.Key == key {
			c := *it
			found = &c
		}
	}
	t.mu.Unlock()
	if found == nil {
		http.NotFound(w, r)
		return
	}
	_ = json.NewEncoder(w).Encode(found)
}

func (t *sampleTracker) handleList(w http.ResponseWriter, r *http.Request) {
	state := r.URL.Query().Get("state")
	page, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || page < 1 {
		page = 1
	}
	t.mu.Lock()
	var match []sampleItem
	for _, it := range t.items {
		if it.State == state {
			match = append(match, *it)
		}
	}
	t.mu.Unlock()
	start := min((page-1)*samplePageSize, len(match))
	end := min(start+samplePageSize, len(match))
	next := 0
	if end < len(match) {
		next = page + 1
	}
	out := struct {
		Items []sampleItem `json:"items"`
		Next  int          `json:"next"`
	}{Items: match[start:end], Next: next}
	if out.Items == nil {
		out.Items = []sampleItem{}
	}
	_ = json.NewEncoder(w).Encode(out)
}

// find returns the item of a key; the caller holds t.mu.
func (t *sampleTracker) find(key string) *sampleItem {
	for _, it := range t.items {
		if it.Key == key {
			return it
		}
	}
	return nil
}

// inspect reads an item from the tracker's memory.
func (t *sampleTracker) inspect(key string) (Inspection, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	it := t.find(key)
	if it == nil {
		return Inspection{}, false
	}
	return Inspection{State: it.State, Comments: append([]string{}, it.Comments...), Title: it.Title, Body: it.Body}, true
}

func (t *sampleTracker) handleComment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	it := t.find(r.PathValue("key"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	if !it.ids[in.ID] {
		if it.ids == nil {
			it.ids = map[string]bool{}
		}
		it.ids[in.ID] = true
		it.Comments = append(it.Comments, in.Text)
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

func (t *sampleTracker) handleMove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		To       string `json:"to"`
		Expected string `json:"expected"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	it := t.find(r.PathValue("key"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	if !slices.Contains(sampleStateNames(), in.To) {
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]any{"error": "unknown_state", "states": sampleStateNames()})
		return
	}
	if t.transitionRefused.Load() {
		writeJSONStatus(w, http.StatusUnprocessableEntity, map[string]string{
			"error": "transition_refused", "message": "the workflow refuses this move",
		})
		return
	}
	if in.Expected != "" && it.State != in.Expected {
		w.WriteHeader(http.StatusConflict)
		_ = json.NewEncoder(w).Encode(map[string]string{"state": it.State})
		return
	}
	it.State = in.To
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// handleCreate makes an item once for each id; a second post of an id answers the item already made.
func (t *sampleTracker) handleCreate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Body  string `json:"body"`
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if key, ok := t.made[in.ID]; ok {
		_ = json.NewEncoder(w).Encode(t.find(key))
		return
	}
	t.next++
	key := fmt.Sprintf("ITEM-%d", t.next)
	it := &sampleItem{Key: key, Title: in.Title, Body: in.Body, State: in.State}
	t.items = append(t.items, it)
	if t.made == nil {
		t.made = map[string]string{}
	}
	t.made[in.ID] = key
	_ = json.NewEncoder(w).Encode(it)
}

// handleEdit sets the title and the body the post holds; a field left out stays.
func (t *sampleTracker) handleEdit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title *string `json:"title"`
		Body  *string `json:"body"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	it := t.find(r.PathValue("key"))
	if it == nil {
		http.NotFound(w, r)
		return
	}
	if in.Title != nil {
		it.Title = *in.Title
	}
	if in.Body != nil {
		it.Body = *in.Body
	}
	_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
}

// handleDelete removes an item; the keys of the other items stay.
func (t *sampleTracker) handleDelete(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, it := range t.items {
		if it.Key == key {
			t.items = slices.Delete(t.items, i, i+1)
			if t.wipe {
				t.items = nil
			}
			_ = json.NewEncoder(w).Encode(map[string]bool{"ok": true})
			return
		}
	}
	http.NotFound(w, r)
}

// sampleStateNames returns the six states, sorted.
func sampleStateNames() []string {
	var names []string
	for _, n := range sampleStates {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func writeJSONStatus(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// label puts word on the item of key as a label; the state does not change. It is false when no item has the key.
func (t *sampleTracker) label(key, word string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	it := t.find(key)
	if it == nil {
		return false
	}
	it.Labels = append(it.Labels, word)
	return true
}
