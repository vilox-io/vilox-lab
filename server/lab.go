package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Fault is a fault-injection rule matched by exact path.
type Fault struct {
	Path    string `json:"path"`
	DelayMs int    `json:"delayMs,omitempty"`
	Status  int    `json:"status,omitempty"`
	Drop    bool   `json:"drop,omitempty"`
	Times   int    `json:"times,omitempty"` // 0 = unlimited
	used    int
}

type Product struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	PriceCents int    `json:"priceCents"`
}

type OrderItem struct {
	ProductID string `json:"productId"`
	Qty       int    `json:"qty"`
}

type Order struct {
	ID         string      `json:"id"`
	TotalCents int         `json:"totalCents"`
	Items      []OrderItem `json:"items"`
	sequence   int         // creation order across runs for the unfiltered API
}

// Lab holds all backend state. Everything is deterministic: the only inputs
// are requests, and POST /qa/reset returns to the initial state.
type Lab struct {
	mux                *http.ServeMux
	instance           string
	deviceOrigin       string
	webOrigin          string
	untrustedTLSOrigin string
	products           []Product

	mu               sync.Mutex
	runs             map[string]*runState
	total            *history
	orderSequence    int
	faults           []*Fault
	unseenKey        string
	unseenClientNext map[string]int
}

func NewLab() *Lab {
	l := &Lab{mux: http.NewServeMux(), instance: rand.Text(), unseenKey: rand.Text(), unseenClientNext: map[string]int{}}
	for i := 1; i <= 20; i++ {
		l.products = append(l.products, Product{ID: fmt.Sprintf("p%02d", i), Name: fmt.Sprintf("Product %d", i), PriceCents: 990 + 100*(i-1)})
	}
	l.reset()
	m := l.mux
	m.HandleFunc("GET /qa/preparation", func(w http.ResponseWriter, request *http.Request) {
		writeJSON(w, 200, map[string]string{"instance": l.instance, "deviceOrigin": l.deviceOrigin,
			"webOrigin": l.webOrigin, "untrustedTlsOrigin": l.untrustedTLSOrigin})
	})
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })
	m.HandleFunc("POST /api/login", l.login)
	l.registerAccounts(m)
	l.registerUnseen(m)
	m.HandleFunc("GET /api/items", l.items)
	m.HandleFunc("GET /api/products", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]any{"products": l.products})
	})
	m.HandleFunc("GET /api/products/{id}", l.product)
	m.HandleFunc("POST /api/orders", l.createOrder)
	m.HandleFunc("GET /api/orders", l.listOrders)
	m.HandleFunc("GET /api/proto", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"proto": r.Proto}) })
	m.HandleFunc("GET /api/slow", l.slow)
	m.HandleFunc("GET /api/flaky", l.flakyHandler)
	m.HandleFunc("GET /api/drop", func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
	m.HandleFunc("GET /api/body/ascii", asciiBodyFixture)
	m.HandleFunc("GET /api/body/binary", binaryBodyFixture)
	m.HandleFunc("GET /api/sse", l.sse)
	m.HandleFunc("GET /api/ws", l.websocket)
	m.HandleFunc("POST /vilox.lab.v1.Lab/Echo", l.grpcEcho)
	l.registerWeb(m)
	m.HandleFunc("GET /qa/state", l.state)
	m.HandleFunc("DELETE /qa/state", l.deleteRun)
	m.HandleFunc("GET /qa/orders", func(w http.ResponseWriter, r *http.Request) {
		run := r.URL.Query().Get("run")
		if run == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "run required"})
			return
		}
		l.mu.Lock()
		orders := l.ordersLocked(l.runs[run], false)
		l.mu.Unlock()
		writeOrders(w, orders)
	})
	m.HandleFunc("POST /qa/reset", func(w http.ResponseWriter, _ *http.Request) {
		l.reset()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	m.HandleFunc("POST /qa/faults", l.addFault)
	m.HandleFunc("DELETE /qa/faults", func(w http.ResponseWriter, _ *http.Request) {
		l.mu.Lock()
		l.faults = nil
		l.mu.Unlock()
		writeJSON(w, 200, map[string]bool{"ok": true})
	})
	return l
}

func (l *Lab) reset() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.runs = map[string]*runState{}
	l.total = &history{counts: map[string]int{}}
	l.orderSequence = 0
	l.faults = nil
	// unseenClientNext persists so consecutive runs still alternate scene variants after a reset.
}

// ServeHTTP records every non-/qa request, applies fault injection to /api
// paths, then dispatches.
func (l *Lab) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// App requests must reach the same instance the host preparation inspected.
	if r.Header.Get("X-Lab-Client") != "" && r.Header.Get("X-Lab-Server-Instance") != l.instance {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "LAB_PREPARATION_SERVER_MISMATCH"})
		return
	}
	if strings.HasPrefix(r.URL.Path, "/qa/") || r.URL.Path == "/healthz" {
		l.mux.ServeHTTP(w, r)
		return
	}
	req := l.beginRequest(r)
	r = r.WithContext(context.WithValue(r.Context(), requestKey{}, req))
	sw := &statusWriter{ResponseWriter: w}
	defer func() { l.finishRequest(req, sw.code()) }()
	if strings.HasPrefix(r.URL.Path, "/api/") && l.applyFaults(sw, r) {
		return
	}
	l.mux.ServeHTTP(sw, r)
}

// applyFaults returns true when the fault fully handled the request.
func (l *Lab) applyFaults(w http.ResponseWriter, r *http.Request) bool {
	q := r.URL.Query()
	delay, _ := strconv.Atoi(q.Get("labDelay"))
	status, _ := strconv.Atoi(q.Get("labStatus"))
	drop := q.Get("labDrop") == "1"
	l.mu.Lock()
	for _, f := range l.faults {
		if f.Path != r.URL.Path || (f.Times > 0 && f.used >= f.Times) {
			continue
		}
		f.used++
		delay = max(delay, f.DelayMs)
		if f.Status != 0 {
			status = f.Status
		}
		drop = drop || f.Drop
		break
	}
	l.mu.Unlock()
	if delay > 0 && !wait(r, time.Duration(min(delay, 30000))*time.Millisecond) {
		return true
	}
	if drop {
		panic(http.ErrAbortHandler)
	}
	if status != 0 {
		writeJSON(w, status, map[string]any{"error": "injected", "status": status})
		return true
	}
	return false
}

// wait blocks for d or until the client goes away; false means the client left.
func wait(r *http.Request, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return true
	case <-r.Context().Done():
		return false
	}
}

func (l *Lab) addFault(w http.ResponseWriter, r *http.Request) {
	var f Fault
	if err := json.NewDecoder(r.Body).Decode(&f); err != nil || !strings.HasPrefix(f.Path, "/") {
		writeJSON(w, 400, map[string]string{"error": "fault needs a path"})
		return
	}
	l.mu.Lock()
	l.faults = append(l.faults, &f)
	l.mu.Unlock()
	writeJSON(w, 201, f)
}

func (l *Lab) login(w http.ResponseWriter, r *http.Request) {
	var body struct{ Username, Password string }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Username == "" {
		writeJSON(w, 400, map[string]string{"error": "username required"})
		return
	}
	run := currentRequest(r)
	l.mu.Lock()
	defer l.mu.Unlock()
	// A new credential attempt replaces this client's prior authenticated session,
	// including when the new password is rejected.
	delete(run.sessions, bearer(r))
	account := run.accounts[body.Username]
	if account == nil || account.Password != body.Password {
		writeJSON(w, 401, map[string]string{"error": "invalid credentials"})
		return
	}
	run.logins++
	run.total.logins++
	account.Counts["login"]++
	token := rand.Text()
	run.sessions[token] = body.Username
	writeJSON(w, 200, map[string]string{"token": token, "username": body.Username,
		"displayName": account.DisplayName, "tier": account.Tier})
}

func (l *Lab) items(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	size, err := strconv.Atoi(r.URL.Query().Get("size"))
	if err != nil || size <= 0 || size > 1000 {
		size = 100
	}
	page = max(page, 0)
	items := []map[string]any{}
	for i := page * size; i < min((page+1)*size, 1000); i++ {
		items = append(items, map[string]any{"id": i, "title": "Item " + strconv.Itoa(i)})
	}
	writeJSON(w, 200, map[string]any{"items": items, "page": page, "size": size, "total": 1000})
}

func (l *Lab) productByID(id string) (Product, bool) {
	for _, p := range l.products {
		if p.ID == id {
			return p, true
		}
	}
	return Product{}, false
}

func (l *Lab) product(w http.ResponseWriter, r *http.Request) {
	p, ok := l.productByID(r.PathValue("id"))
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "no such product"})
		return
	}
	writeJSON(w, 200, p)
}

func (l *Lab) createOrder(w http.ResponseWriter, r *http.Request) {
	var body struct{ Items []OrderItem }
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Items) == 0 {
		writeJSON(w, 400, map[string]string{"error": "order needs items"})
		return
	}
	total := 0
	for _, it := range body.Items {
		p, ok := l.productByID(it.ProductID)
		if !ok || it.Qty <= 0 {
			writeJSON(w, 400, map[string]string{"error": "bad item " + it.ProductID})
			return
		}
		total += p.PriceCents * it.Qty
	}
	l.mu.Lock()
	run := currentRequest(r)
	// Each prepared run owns its order sequence as well as its order list.
	// Concurrent devices must not change one another's first-order identity.
	l.orderSequence++
	o := Order{ID: fmt.Sprintf("O-%04d", len(run.orders)+1), TotalCents: total, Items: body.Items, sequence: l.orderSequence}
	run.orders = append(run.orders, o)
	l.mu.Unlock()
	writeJSON(w, 201, o)
}

func (l *Lab) listOrders(w http.ResponseWriter, r *http.Request) {
	req := currentRequest(r)
	aggregate := req.record.Run == ""
	l.mu.Lock()
	orders := l.ordersLocked(req.runState, aggregate)
	l.mu.Unlock()
	if aggregate {
		sortOrders(orders)
	}
	writeOrders(w, orders)
}

func writeOrders(w http.ResponseWriter, out []Order) {
	slices.Reverse(out)
	writeJSON(w, 200, map[string]any{"orders": out})
}

func (l *Lab) slow(w http.ResponseWriter, r *http.Request) {
	ms, err := strconv.Atoi(r.URL.Query().Get("ms"))
	if err != nil || ms < 0 {
		ms = 3000
	}
	if wait(r, time.Duration(min(ms, 30000))*time.Millisecond) {
		writeJSON(w, 200, map[string]any{"done": true, "ms": ms})
	}
}

func (l *Lab) flakyHandler(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Query().Get("key")
	fails, err := strconv.Atoi(r.URL.Query().Get("fails"))
	if err != nil {
		fails = 1
	}
	l.mu.Lock()
	run := currentRequest(r)
	run.flaky[key]++
	n := run.flaky[key]
	l.mu.Unlock()
	if n <= fails {
		writeJSON(w, 503, map[string]any{"error": "flaky", "attempt": n})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "attempt": n})
}

func (l *Lab) sse(w http.ResponseWriter, r *http.Request) {
	count, err := strconv.Atoi(r.URL.Query().Get("count"))
	if err != nil || count <= 0 || count > 1000 {
		count = 3
	}
	interval, err := strconv.Atoi(r.URL.Query().Get("intervalMs"))
	if err != nil || interval < 0 {
		interval = 100
	}
	l.mu.Lock()
	run := currentRequest(r)
	run.sseStreams++
	run.total.sseStreams++
	l.mu.Unlock()
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(200)
	for i := 1; i <= count; i++ {
		if i > 1 && !wait(r, time.Duration(interval)*time.Millisecond) {
			return
		}
		fmt.Fprintf(w, "id: %d\nevent: tick\ndata: tick-%d\n\n", i, i)
		if rc.Flush() != nil {
			return
		}
	}
	fmt.Fprint(w, "event: done\ndata: done\n\n")
	_ = rc.Flush()
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// statusWriter captures the status code; Unwrap lets http.ResponseController
// reach Flush and Hijack on the real writer.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = 200
	}
	return s.ResponseWriter.Write(b)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusWriter) code() int { return s.status }

// hijacked marks a request whose connection was taken over (WebSocket).
func (s *statusWriter) hijacked() { s.status = http.StatusSwitchingProtocols }
