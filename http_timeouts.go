package main

import (
	"net/http"
	"strings"
	"time"
)

const (
	// Request bodies are small for almost every API call. Binary uploads get a
	// separate, generous limit so slow links can still transfer a 200 MiB kernel.
	panelDefaultReadTimeout = 60 * time.Second
	panelUploadReadTimeout  = 30 * time.Minute

	// Most panel responses are small JSON documents. Long-running maintenance
	// and snapshot endpoints are allowed more time without disabling protection
	// for the rest of the API.
	panelDefaultWriteTimeout = 5 * time.Minute
	panelLongWriteTimeout    = 30 * time.Minute

	// The public reverse proxy intentionally supports streaming responses. Its
	// body-read deadline is bounded, while the response write deadline is
	// cleared as soon as the proxy flushes bytes (SSE/long downloads).
	proxyBodyReadTimeout     = 30 * time.Minute
	proxyDefaultWriteTimeout = 30 * time.Minute
)

func requestHasBody(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.ContentLength != 0 {
		return true
	}
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return false
	default:
		return true
	}
}

func panelReadTimeout(path string) time.Duration {
	if isBinaryUploadPath(path) {
		return panelUploadReadTimeout
	}
	return panelDefaultReadTimeout
}

func isLongRunningPanelPath(path string) bool {
	switch {
	case strings.HasPrefix(path, "/api/mam/kernel/"),
		strings.HasPrefix(path, "/api/mam/singbox/"),
		strings.HasPrefix(path, "/api/mam/mosdns/"),
		strings.HasPrefix(path, "/api/mam/panel/"),
		strings.HasPrefix(path, "/api/mam/snapshots"),
		strings.HasPrefix(path, "/api/mam/diag/"),
		strings.HasPrefix(path, "/api/mam/doctor/"),
		path == "/api/mam/external/cftunnel/install",
		path == "/mcp":
		return true
	default:
		return false
	}
}

func panelWriteTimeout(path string) time.Duration {
	if isLongRunningPanelPath(path) {
		return panelLongWriteTimeout
	}
	return panelDefaultWriteTimeout
}

// withPanelTimeouts is the outermost handler wrapper for the management panel.
// It is deliberately installed before authMiddleware so ResponseController
// still has the raw net/http ResponseWriter and can set connection deadlines.
//
// ReadHeaderTimeout/IdleTimeout remain on the server; this wrapper only bounds
// request-body reads and response writes per route.
func withPanelTimeouts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		now := time.Now()
		if requestHasBody(r) {
			_ = rc.SetReadDeadline(now.Add(panelReadTimeout(r.URL.Path)))
		}
		_ = rc.SetWriteDeadline(now.Add(panelWriteTimeout(r.URL.Path)))
		next.ServeHTTP(w, r)
	})
}

// flushDeadlineWriter clears the response write deadline on the first flush.
// This keeps a bounded deadline for ordinary responses while allowing SSE,
// long downloads and other streamed responses to outlive it. WebSocket
// upgrades are hijacked by the standard library, which clears both deadlines.
type flushDeadlineWriter struct {
	http.ResponseWriter
	cleared bool
}

func (w *flushDeadlineWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *flushDeadlineWriter) Flush() {
	if !w.cleared {
		_ = http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Time{})
		w.cleared = true
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// withProxyTimeouts bounds request bodies and provides a default response
// deadline for the LAN reverse proxy, but clears that deadline as soon as the
// proxy flushes a streamed response.
func withProxyTimeouts(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		now := time.Now()
		if requestHasBody(r) {
			_ = rc.SetReadDeadline(now.Add(proxyBodyReadTimeout))
		}
		_ = rc.SetWriteDeadline(now.Add(proxyDefaultWriteTimeout))
		next.ServeHTTP(&flushDeadlineWriter{ResponseWriter: w}, r)
	})
}
