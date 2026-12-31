package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleNetwork = `
config interface 'loopback'
	option device 'lo'
	option proto 'static'
	option ipaddr '127.0.0.1'

config interface 'lan'
	option device 'br-lan'
	option proto 'static'
	option ipaddr '192.168.1.1'
	option netmask '255.255.255.0'

config interface 'wan'
	option device 'eth1'
	option proto 'pppoe'
	option username 'user@isp'
	option password 'secret'
	option metric '10'
`

func setupRouterEnv(t *testing.T, openwrt bool) string {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(cfg, "network"), []byte(sampleNetwork), 0o600)
	_ = os.WriteFile(filepath.Join(cfg, "dhcp"), []byte("config dhcp 'lan'\n\toption interface 'lan'\n\toption start '100'\n\toption limit '150'\n"), 0o600)
	_ = os.WriteFile(filepath.Join(cfg, "firewall"), []byte("config zone\n\toption name 'wan'\n"), 0o600)

	oldCfg, oldBak, oldRel, oldLook, oldRun := routerConfigDir, routerBackupDir, routerReleaseFile, routerLookPath, routerRun
	routerConfigDir = cfg
	routerBackupDir = filepath.Join(dir, "backups")
	routerReleaseFile = filepath.Join(dir, "openwrt_release")
	if openwrt {
		_ = os.WriteFile(routerReleaseFile, []byte("DISTRIB_ID='ImmortalWrt'\n"), 0o644)
	}
	routerLookPath = func(string) (string, error) { return "/sbin/uci", nil }
	routerRun = func(name string, args ...string) (string, error) {
		if name == "ubus" && len(args) > 2 && args[2] == "dump" {
			return `{"interface":[{"interface":"wan","up":true,"device":"pppoe-wan","proto":"pppoe","ipv4-address":[{"address":"100.64.1.2"}],"route":[{"target":"0.0.0.0","nexthop":"100.64.1.1"}]}]}`, nil
		}
		if name == "ip" {
			return "default via 100.64.1.1 dev pppoe-wan metric 10", nil
		}
		return "", nil
	}
	t.Cleanup(func() {
		routerConfigDir, routerBackupDir, routerReleaseFile, routerLookPath, routerRun = oldCfg, oldBak, oldRel, oldLook, oldRun
	})
	return cfg
}

func TestUCIParseRoundTripPreservesUnknown(t *testing.T) {
	f := parseUCI(sampleNetwork + "\nconfig device\n\toption name 'br-lan'\n\tlist ports 'eth0'\n\tlist ports 'eth2'\n")
	out := f.String()
	for _, want := range []string{"config interface 'wan'", "option username 'user@isp'", "list ports 'eth0'", "list ports 'eth2'"} {
		if !strings.Contains(out, want) {
			t.Fatalf("round trip lost %q:\n%s", want, out)
		}
	}
}

func TestRouterValidation(t *testing.T) {
	bad := []wanEditReq{
		{Name: "lan", Proto: "dhcp"},
		{Name: "wan", Proto: "pppoe"},
		{Name: "wan", Proto: "static", IPAddr: "999.1.1.1", Netmask: "255.255.255.0", Gateway: "1.1.1.1"},
		{Name: "wan", Proto: "dhcp", Metric: 9999},
		{Name: "wan", Proto: "dhcp", Role: "boss"},
		{Name: "wan;rm", Proto: "dhcp"},
	}
	for _, r := range bad {
		if validateWANEdit(r) == nil {
			t.Fatalf("expected invalid: %+v", r)
		}
	}
	if err := validateLANEdit(lanEditReq{IPAddr: "192.168.1.1", Netmask: "255.255.255.0", Start: 200, Limit: 100}); err == nil {
		t.Fatal("expected dhcp pool overflow invalid")
	}
	if err := validateForward(forwardReq{Name: "x", SrcDPort: "70000", DestIP: "192.168.1.5"}); err == nil {
		t.Fatal("expected bad port invalid")
	}
}

func TestRouterStatusOpenWrt(t *testing.T) {
	setupRouterEnv(t, true)
	st := routerStatus()
	if st["read_only"] != false {
		t.Fatalf("expected writable: %v", st)
	}
	wans := st["wans"].([]map[string]any)
	if len(wans) != 1 || wans[0]["up"] != true || wans[0]["has_password"] != true {
		t.Fatalf("bad wans: %v", wans)
	}
	if _, leaked := wans[0]["password"]; leaked {
		t.Fatal("password must never be returned")
	}
}

func TestRouterReadOnlyDegrade(t *testing.T) {
	setupRouterEnv(t, false)
	st := routerStatus()
	if st["read_only"] != true || st["reason"] == "" {
		t.Fatalf("expected read-only degrade: %v", st)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/mam/router/wan", strings.NewReader(`{"name":"wan","proto":"dhcp"}`))
	handleRouterWANSave(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("write in read-only mode must be 403, got %d", rec.Code)
	}
}

func TestRouterWANSaveAndForwardLifecycle(t *testing.T) {
	cfg := setupRouterEnv(t, true)
	// WAN 改 DHCP + 角色/优先级，旧 PPPoE 凭据应清除
	rec := httptest.NewRecorder()
	handleRouterWANSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"wan","proto":"dhcp","metric":20,"role":"backup"}`)))
	if rec.Code != 200 {
		t.Fatalf("wan save: %d %s", rec.Code, rec.Body)
	}
	b, _ := os.ReadFile(filepath.Join(cfg, "network"))
	if strings.Contains(string(b), "secret") || !strings.Contains(string(b), "option mam_role 'backup'") {
		t.Fatalf("wan save wrong:\n%s", b)
	}
	// 端口转发增/重/删
	rec = httptest.NewRecorder()
	handleRouterForwardSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"nas","src_dport":"5000","dest_ip":"192.168.1.10","proto":"tcp"}`)))
	if rec.Code != 200 {
		t.Fatalf("forward add: %d %s", rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	handleRouterForwardSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"nas2","src_dport":"5000","dest_ip":"192.168.1.11","proto":"tcp"}`)))
	if rec.Code != 400 {
		t.Fatalf("duplicate port must be rejected, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	handleRouterForwardDelete(rec, httptest.NewRequest(http.MethodPost, "/x", strings.NewReader(`{"name":"nas"}`)))
	if rec.Code != 200 {
		t.Fatalf("forward delete: %d %s", rec.Code, rec.Body)
	}
	fb, _ := os.ReadFile(filepath.Join(cfg, "firewall"))
	if strings.Contains(string(fb), "redirect") {
		t.Fatalf("forward not deleted:\n%s", fb)
	}
}

func TestRouterReloadFailureRollsBack(t *testing.T) {
	cfg := setupRouterEnv(t, true)
	orig, _ := os.ReadFile(filepath.Join(cfg, "network"))
	routerRun = func(name string, args ...string) (string, error) {
		return "reload boom", errors.New("exit 1")
	}
	rec := httptest.NewRecorder()
	handleRouterWANSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"wan","proto":"dhcp"}`)))
	if rec.Code != 400 {
		t.Fatalf("expected 400 on reload failure, got %d", rec.Code)
	}
	var resp map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &resp)
	if resp["backup"] == "" || !strings.Contains(resp["error"].(string), "已自动恢复备份") {
		t.Fatalf("rollback not reported: %v", resp)
	}
	after, _ := os.ReadFile(filepath.Join(cfg, "network"))
	if string(after) != string(orig) {
		t.Fatalf("config not rolled back:\n%s", after)
	}
}
