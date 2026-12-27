package main

import (
	"cmp"
	"maps"
	"net/http"
	"slices"
	"strings"
)

const maxRecorded = 200

// Request is one recorded request, exposed by GET /qa/state.
type Request struct {
	Method string `json:"method"`
	Path   string `json:"path"`
	Query  string `json:"query,omitempty"`
	Proto  string `json:"proto"`
	Client string `json:"client,omitempty"`
	Run    string `json:"run,omitempty"`
	Status int    `json:"status"`
}

type history struct {
	counts     map[string]int
	requests   []*Request
	logins     int
	wsMessages int
	sseStreams int
	grpcCalls  int
}

func (h *history) record(key string, rec *Request) {
	h.counts[key]++
	h.requests = append(h.requests, rec)
	if len(h.requests) > maxRecorded {
		h.requests[0] = nil
		h.requests = h.requests[1:]
	}
}

type runState struct {
	history
	orders   []Order
	unseen   unseenRun
	flaky    map[string]int
	accounts map[string]*Account
	sessions map[string]string // token to username, scoped to this run
}

func (l *Lab) runLocked(id string) *runState {
	run := l.runs[id]
	if run == nil {
		run = &runState{
			history:  history{counts: map[string]int{}},
			flaky:    map[string]int{},
			accounts: map[string]*Account{},
			sessions: map[string]string{},
		}
		l.runs[id] = run
	}
	return run
}

// Bind once, before fault delays or body reads. Deleting a run or resetting
// Lab detaches its state even if a request finishes after the ID is reused.
type requestState struct {
	*runState
	total      *history
	record     *Request
	submission *unseenSubmission
}

type requestKey struct{}

func currentRequest(r *http.Request) *requestState {
	return r.Context().Value(requestKey{}).(*requestState)
}

func (l *Lab) beginRequest(r *http.Request) *requestState {
	rec := &Request{
		Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Proto: r.Proto,
		Client: r.Header.Get("X-Lab-Client"), Run: r.Header.Get("X-Lab-Run"),
	}
	key := rec.Method + " " + rec.Path
	l.mu.Lock()
	defer l.mu.Unlock()
	req := &requestState{runState: l.runLocked(rec.Run), total: l.total, record: rec}
	if key == unseenSubmitRoute {
		// The scene accepts only a JSON body. Never publish stray input in a URL.
		rec.Query = ""
		if rec.Run != "" {
			req.submission = req.unseen.beginSubmission(rec, r.RemoteAddr)
		}
	}
	req.history.record(key, rec)
	req.total.record(key, rec)
	return req
}

func (l *Lab) finishRequest(req *requestState, status int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	req.record.Status = status
	if req.submission != nil {
		req.unseen.finishSubmission(req.submission, status)
	}
}

func (l *Lab) deleteRun(w http.ResponseWriter, r *http.Request) {
	ids := r.URL.Query()["run"]
	if len(ids) != 1 || strings.TrimSpace(ids[0]) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "one run required"})
		return
	}
	id := ids[0]
	l.mu.Lock()
	delete(l.runs, id)
	// Global counters still cover the whole interval since /qa/reset.
	l.total.requests = slices.DeleteFunc(l.total.requests, func(req *Request) bool { return req.Run == id })
	l.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (l *Lab) ordersLocked(run *runState, aggregate bool) []Order {
	out := []Order{}
	if !aggregate {
		if run != nil {
			out = append(out, run.orders...)
		}
		return out
	}
	for _, run := range l.runs {
		out = append(out, run.orders...)
	}
	return out
}

func sortOrders(orders []Order) {
	slices.SortFunc(orders, func(a, b Order) int { return cmp.Compare(a.sequence, b.sequence) })
}

func (l *Lab) state(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("run")
	l.mu.Lock()
	run := l.runs[id]
	h := l.total
	if id != "" {
		if run != nil {
			h = &run.history
		} else {
			h = &history{counts: map[string]int{}}
		}
	}
	orders := l.ordersLocked(run, id == "")
	requests := make([]Request, len(h.requests))
	for i, rec := range h.requests {
		requests[i] = *rec
	}
	faults := make([]Fault, len(l.faults))
	for i, f := range l.faults {
		faults[i] = *f
	}
	snapshot := map[string]any{
		"counts": maps.Clone(h.counts), "requests": requests, "logins": h.logins, "orders": orders,
		"wsMessages": h.wsMessages, "sseStreams": h.sseStreams, "grpcCalls": h.grpcCalls, "faults": faults,
	}
	l.mu.Unlock()
	if id == "" {
		sortOrders(orders)
	}
	writeJSON(w, http.StatusOK, snapshot)
}
