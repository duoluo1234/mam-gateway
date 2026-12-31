package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestQBittorrentNotify(t *testing.T) {
	var gotPort atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_ = r.ParseForm()
			if r.Form.Get("username") != "admin" || r.Form.Get("password") != "secret" {
				fmt.Fprint(w, "Fails.")
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "x"})
			fmt.Fprint(w, "Ok.")
		case "/api/v2/app/setPreferences":
			_ = r.ParseForm()
			var prefs struct {
				ListenPort int  `json:"listen_port"`
				RandomPort bool `json:"random_port"`
			}
			_ = json.Unmarshal([]byte(r.Form.Get("json")), &prefs)
			gotPort.Store(int64(prefs.ListenPort))
		case "/api/v2/app/preferences":
			fmt.Fprint(w, `{"listen_port":51413}`)
		}
	}))
	defer srv.Close()
	rule := STUNTunnelRule{NotifyMode: "qbittorrent", NotifyURL: srv.URL, NotifyUsername: "admin", NotifyPassword: "secret"}
	if _, err := testSTUNNotify(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := fireSTUNNotify(rule, 54321); err != nil {
		t.Fatal(err)
	}
	if gotPort.Load() != 54321 {
		t.Fatalf("port=%d", gotPort.Load())
	}
	rule.NotifyPassword = "wrong"
	if _, err := fireSTUNNotify(rule, 1); err == nil {
		t.Fatal("wrong password should fail")
	}
}

func TestTransmissionNotify(t *testing.T) {
	var gotPort atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Transmission-Session-Id") != "sess1" {
			w.Header().Set("X-Transmission-Session-Id", "sess1")
			w.WriteHeader(http.StatusConflict)
			return
		}
		var req struct {
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Method == "session-set" {
			gotPort.Store(int64(req.Arguments["peer-port"].(float64)))
		}
		fmt.Fprint(w, `{"result":"success","arguments":{"peer-port":51413}}`)
	}))
	defer srv.Close()
	rule := STUNTunnelRule{NotifyMode: "transmission", NotifyURL: srv.URL}
	if _, err := testSTUNNotify(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := fireSTUNNotify(rule, 23456); err != nil {
		t.Fatal(err)
	}
	if gotPort.Load() != 23456 {
		t.Fatalf("port=%d", gotPort.Load())
	}
}

func TestDelugeNotify(t *testing.T) {
	var gotPort atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		switch req.Method {
		case "auth.login":
			if req.Params[0] != "deluge" {
				fmt.Fprint(w, `{"result":false,"error":null,"id":1}`)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "_session_id", Value: "x"})
			fmt.Fprint(w, `{"result":true,"error":null,"id":1}`)
		case "web.connected":
			fmt.Fprint(w, `{"result":true,"error":null,"id":1}`)
		case "core.set_config":
			cfg := req.Params[0].(map[string]any)
			ports := cfg["listen_ports"].([]any)
			gotPort.Store(int64(ports[0].(float64)))
			fmt.Fprint(w, `{"result":null,"error":null,"id":1}`)
		case "core.get_config_values":
			fmt.Fprint(w, `{"result":{"listen_ports":[6881,6881]},"error":null,"id":1}`)
		}
	}))
	defer srv.Close()
	rule := STUNTunnelRule{NotifyMode: "deluge", NotifyURL: srv.URL, NotifyPassword: "deluge"}
	if _, err := testSTUNNotify(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := fireSTUNNotify(rule, 34567); err != nil {
		t.Fatal(err)
	}
	if gotPort.Load() != 34567 {
		t.Fatalf("port=%d", gotPort.Load())
	}
	rule.NotifyPassword = "wrong"
	if _, err := fireSTUNNotify(rule, 1); err == nil {
		t.Fatal("wrong password should fail")
	}
}

func TestUTorrentNotify(t *testing.T) {
	var gotPort atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gui/token.html" {
			fmt.Fprint(w, `<div id='token' style='display:none;'>TOK123</div>`)
			return
		}
		if r.URL.Query().Get("token") != "TOK123" {
			w.WriteHeader(400)
			return
		}
		switch r.URL.Query().Get("action") {
		case "setsetting":
			if r.URL.Query().Get("s") == "bind_port" {
				gotPort.Store(r.URL.Query().Get("v"))
			}
			fmt.Fprint(w, `{}`)
		case "getsettings":
			fmt.Fprint(w, `{"settings":[["bind_port",1,"6881"]]}`)
		}
	}))
	defer srv.Close()
	rule := STUNTunnelRule{NotifyMode: "utorrent", NotifyURL: srv.URL, NotifyUsername: "admin", NotifyPassword: "pw"}
	if _, err := testSTUNNotify(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := fireSTUNNotify(rule, 45678); err != nil {
		t.Fatal(err)
	}
	if gotPort.Load() != "45678" {
		t.Fatalf("port=%v", gotPort.Load())
	}
}

func TestAria2Notify(t *testing.T) {
	var gotPort atomic.Value
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string `json:"method"`
			Params []any  `json:"params"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		if len(req.Params) == 0 || req.Params[0] != "token:mysecret" {
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":"mam","error":{"code":1,"message":"Unauthorized"}}`)
			return
		}
		switch req.Method {
		case "aria2.changeGlobalOption":
			opts := req.Params[1].(map[string]any)
			gotPort.Store(opts["listen-port"])
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":"mam","result":"OK"}`)
		case "aria2.getGlobalOption":
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":"mam","result":{"listen-port":"6881"}}`)
		}
	}))
	defer srv.Close()
	rule := STUNTunnelRule{NotifyMode: "aria2", NotifyURL: srv.URL, NotifyPassword: "mysecret"}
	if _, err := testSTUNNotify(rule); err != nil {
		t.Fatal(err)
	}
	if _, err := fireSTUNNotify(rule, 56789); err != nil {
		t.Fatal(err)
	}
	if gotPort.Load() != "56789" {
		t.Fatalf("port=%v", gotPort.Load())
	}
	rule.NotifyPassword = "wrong"
	if _, err := fireSTUNNotify(rule, 1); err == nil {
		t.Fatal("wrong secret should fail")
	}
}

func TestNotifyURLValidation(t *testing.T) {
	for _, bad := range []string{
		"http://169.254.169.254/latest/meta-data",
		"http://metadata.google.internal/computeMetadata/v1",
		"ftp://192.168.1.20:8080",
		"http://user:pass@192.168.1.20:8080",
	} {
		if err := validateSTUNNotifyURL(bad); err == nil {
			t.Fatalf("should reject %s", bad)
		}
	}
	for _, good := range []string{"http://192.168.1.20:8080", "http://127.0.0.1:8080", "https://nas.lan:9091"} {
		// nas.lan may not resolve in test env; only check IP forms strictly
		if strings.Contains(good, "nas.lan") {
			continue
		}
		if err := validateSTUNNotifyURL(good); err != nil {
			t.Fatalf("should allow %s: %v", good, err)
		}
	}
	// Panel itself blocked
	old := panelListenAddr
	panelListenAddr = ":10447"
	defer func() { panelListenAddr = old }()
	if err := validateSTUNNotifyURL("http://127.0.0.1:10447"); err == nil {
		t.Fatal("panel itself should be blocked")
	}
}
