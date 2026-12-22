package trackertest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
}

// sampleTracker is an in-memory tracker behind an HTTP server on 127.0.0.1.
type sampleTracker struct {
	srv   *httptest.Server
	token string

	limited      atomic.Bool // every request answers 429
	writeRefused atomic.Bool // every POST answers 403

	mu    sync.Mutex
	items []*sampleItem // in key order: items[n-1] is ITEM-n
}

func newSampleTracker(token string) *sampleTracker {
	t := &sampleTracker{token: token}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /items/{key}", t.handleGet)
	mux.HandleFunc("GET /items", t.handleList)
	t.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if t.limited.Load() {
			http.Error(w, "too many requests", http.StatusTooManyRequests)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+t.token {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if r.Method == http.MethodPost && t.writeRefused.Load() {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		mux.ServeHTTP(w, r)
	}))
	return t
}

func (t *sampleTracker) add(title, body, state string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	key := fmt.Sprintf("ITEM-%d", len(t.items)+1)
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
