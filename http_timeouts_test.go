package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	readDeadline  time.Time
	writeDeadline time.Time
	flushed       int
}

func (d *deadlineRecorder) SetReadDeadline(t time.Time) error {
	d.readDeadline = t
	return nil
}

func (d *deadlineRecorder) SetWriteDeadline(t time.Time) error {
	d.writeDeadline = t
	return nil
}

func (d *deadlineRecorder) Flush() {
	d.flushed++
}

func TestPanelTimeoutRouting(t *testing.T) {
	if got := panelReadTimeout("/api/mam/kernel/upload"); got != panelUploadReadTimeout {
		t.Fatalf("kernel upload read timeout = %v", got)
	}
	if got := panelReadTimeout("/api/mam/overview"); got != panelDefaultReadTimeout {
		t.Fatalf("normal read timeout = %v", got)
	}
	if got := panelWriteTimeout("/api/mam/snapshots/download"); got != panelLongWriteTimeout {
		t.Fatalf("snapshot write timeout = %v", got)
	}
	if got := panelWriteTimeout("/api/mam/overview"); got != panelDefaultWriteTimeout {
		t.Fatalf("normal write timeout = %v", got)
	}
	for _, p := range []string{
		"/api/mam/kernel/upgrade",
		"/api/mam/singbox/upload",
		"/api/mam/mosdns/upgrade",
		"/api/mam/panel/upgrade",
		"/api/mam/snapshots/restore",
		"/api/mam/diag/egress",
		"/mcp",
	} {
		if !isLongRunningPanelPath(p) {
			t.Errorf("%s should use the long-running response timeout", p)
		}
	}
	if isLongRunningPanelPath("/api/mam/overview") {
		t.Fatal("overview must keep the short response timeout")
	}

	now := time.Now()
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	var gotRead, gotWrite time.Time
	h := withPanelTimeouts(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRead = w.(*deadlineRecorder).readDeadline
		gotWrite = w.(*deadlineRecorder).writeDeadline
	}))
	req := httptest.NewRequest(http.MethodPut, "/api/mam/rules/custom", strings.NewReader(`{"direct":[]}`))
	h.ServeHTTP(w, req)
	if gotRead.IsZero() || gotWrite.IsZero() {
		t.Fatalf("deadlines not set: read=%v write=%v", gotRead, gotWrite)
	}
	if gotRead.Before(now.Add(panelDefaultReadTimeout-time.Second)) || gotRead.After(now.Add(panelDefaultReadTimeout+time.Second)) {
		t.Fatalf("unexpected read deadline: %v", gotRead)
	}
	if gotWrite.Before(now.Add(panelDefaultWriteTimeout-time.Second)) || gotWrite.After(now.Add(panelDefaultWriteTimeout+time.Second)) {
		t.Fatalf("unexpected write deadline: %v", gotWrite)
	}

	// GET without a body must not take a read-body deadline.
	w2 := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h.ServeHTTP(w2, httptest.NewRequest(http.MethodGet, "/api/mam/overview", nil))
	if !w2.readDeadline.IsZero() {
		t.Fatalf("GET without body received a read deadline: %v", w2.readDeadline)
	}
}

func TestProxyFlushClearsWriteDeadline(t *testing.T) {
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	h := withProxyTimeouts(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := w.(*flushDeadlineWriter).ResponseWriter.(*deadlineRecorder).writeDeadline; got.IsZero() {
			t.Fatal("proxy write deadline was not set")
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Hour))
		_ = http.NewResponseController(w).Flush()
	}))
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://example.test/", nil))
	if w.flushed == 0 {
		t.Fatal("proxy Flush did not reach the underlying writer")
	}
	if !w.writeDeadline.IsZero() {
		t.Fatalf("write deadline not cleared after flush: %v", w.writeDeadline)
	}
	if !w.readDeadline.IsZero() {
		t.Fatalf("GET should not receive a body read deadline: %v", w.readDeadline)
	}
}

func TestProxyBodyReadDeadline(t *testing.T) {
	w := &deadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
	var gotRead time.Time
	h := withProxyTimeouts(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotRead = w.(*flushDeadlineWriter).ResponseWriter.(*deadlineRecorder).readDeadline
	}))
	req := httptest.NewRequest(http.MethodPost, "http://example.test/upload", strings.NewReader("payload"))
	h.ServeHTTP(w, req)
	if gotRead.IsZero() {
		t.Fatal("POST without body read deadline")
	}
}
