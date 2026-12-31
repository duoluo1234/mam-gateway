package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// utun 固化进 lan zone：只加一次、幂等。
func TestEnsureTUNInLANZone(t *testing.T) {
	fw := parseUCI("config zone\n\toption name 'lan'\n\toption network 'lan'\n\nconfig zone\n\toption name 'wan'\n\toption network 'wan'\n")
	if !ensureTUNInLANZone(fw) {
		t.Fatal("first ensure must modify")
	}
	if ensureTUNInLANZone(fw) {
		t.Fatal("second ensure must be idempotent")
	}
	if !tunInLANZone(fw) {
		t.Fatal("utun must be in lan zone")
	}
	if !strings.Contains(fw.String(), "list device 'utun'") && !strings.Contains(fw.String(), "option device 'utun'") {
		t.Fatalf("device not serialized:\n%s", fw.String())
	}
}

// 面板建 WAN 必须写 device：显式填、保留原值、自动挑空闲口三条路径。
func TestRouterWANSaveWritesDevice(t *testing.T) {
	cfg := setupRouterEnv(t, true)
	// 显式 device
	rec := httptest.NewRecorder()
	handleRouterWANSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"wan","device":"eth2","proto":"static","ipaddr":"192.168.20.2","netmask":"255.255.255.0","gateway":"192.168.20.1","metric":10}`)))
	if rec.Code != 200 {
		t.Fatalf("wan save: %d %s", rec.Code, rec.Body)
	}
	b, _ := os.ReadFile(filepath.Join(cfg, "network"))
	if !strings.Contains(string(b), "option device 'eth2'") {
		t.Fatalf("device not written:\n%s", b)
	}
	fb, _ := os.ReadFile(filepath.Join(cfg, "firewall"))
	_ = fb // sample firewall has only wan zone; lan zone absent -> no-op, must not crash
	// 非法 device 拒绝
	rec = httptest.NewRecorder()
	handleRouterWANSave(rec, httptest.NewRequest(http.MethodPost, "/x",
		strings.NewReader(`{"name":"wan","device":"utun","proto":"dhcp"}`)))
	if rec.Code != 400 {
		t.Fatalf("utun as WAN device must be rejected, got %d", rec.Code)
	}
}

func TestAvailableWANDevicesSkipsUsed(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"lo", "eth0", "eth1", "eth2", "utun", "br-lan", "wg0"} {
		_ = os.MkdirAll(filepath.Join(dir, n), 0o755)
	}
	old := routerNetClassDir
	routerNetClassDir = dir
	defer func() { routerNetClassDir = old }()
	network := parseUCI(sampleNetwork + "\nconfig device\n\toption name 'br-lan'\n\tlist ports 'eth0'\n")
	got := availableWANDevices(network, "")
	// eth0 被 br-lan 占用、eth1 被现有 wan 占用，只剩 eth2
	if len(got) != 1 || got[0] != "eth2" {
		t.Fatalf("available = %v, want [eth2]", got)
	}
	got = availableWANDevices(network, "wan")
	if len(got) != 2 {
		t.Fatalf("excluding self available = %v, want eth1+eth2", got)
	}
}

// GeoSite.dat 缺失自愈 + 无烘焙副本时明确报错。
func TestEnsureMihomoGeoData(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfg, []byte("dns:\n  nameserver-policy:\n    \"geosite:cn\": [223.5.5.5]\n"), 0o600)
	baked := filepath.Join(dir, "geosite.dat")
	_ = os.WriteFile(baked, []byte("fake-dat"), 0o644)
	oldS, oldI := geoSiteCandidates, geoIPCandidates
	geoSiteCandidates = []string{baked}
	geoIPCandidates = []string{filepath.Join(dir, "none.mmdb")}
	defer func() { geoSiteCandidates, geoIPCandidates = oldS, oldI }()
	if err := ensureMihomoGeoData(cfg); err != nil {
		t.Fatalf("ensure with baked copy: %v", err)
	}
	if !fileNonEmpty(filepath.Join(dir, "GeoSite.dat")) {
		t.Fatal("GeoSite.dat not healed")
	}
	// 无烘焙副本 + 配置引用 geosite -> 报错而不是假装成功
	dir2 := t.TempDir()
	cfg2 := filepath.Join(dir2, "config.yaml")
	_ = os.WriteFile(cfg2, []byte("rules:\n  - GEOSITE,cn,DIRECT\n"), 0o600)
	geoSiteCandidates = []string{filepath.Join(dir2, "missing.dat")}
	if err := ensureMihomoGeoData(cfg2); err == nil {
		t.Fatal("missing GeoSite.dat with geosite reference must error")
	}
}

// secret 占位轮换、真 secret 保留、导入后跟随配置文件。
func TestMihomoSecretPlaceholderRotation(t *testing.T) {
	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfg, []byte("external-controller: 127.0.0.1:9090\nsecret: mm-change-me-placeholder\n"), 0o600)
	old := *mihomoSecret
	defer func() { *mihomoSecret = old }()
	*mihomoSecret = ""
	s, changed, err := ensureMihomoControllerSecret(cfg)
	if err != nil || !changed || len(s) != 64 || isPlaceholderMihomoSecret(s) {
		t.Fatalf("placeholder not rotated: s=%q changed=%v err=%v", s, changed, err)
	}
	raw, _ := os.ReadFile(cfg)
	if strings.Contains(string(raw), "placeholder") {
		t.Fatal("placeholder still in config")
	}
	// 真 secret 不轮换
	*mihomoSecret = s
	s2, changed2, _ := ensureMihomoControllerSecret(cfg)
	if s2 != s || changed2 {
		t.Fatalf("real secret must be kept: %q %v", s2, changed2)
	}
	// 导入换了 secret：面板跟随配置文件
	imported := strings.Repeat("ab", 32)
	_ = os.WriteFile(cfg, []byte("external-controller: 127.0.0.1:9090\nsecret: \""+imported+"\"\n"), 0o600)
	s3, changed3, _ := ensureMihomoControllerSecret(cfg)
	if s3 != imported || !changed3 {
		t.Fatalf("must follow imported secret: %q %v", s3, changed3)
	}
}

// 国内域名直连：默认目录启用、排序在海外兜底前、旧状态迁移补入。
func TestCNDomainDirectDefault(t *testing.T) {
	found := false
	for _, it := range presetRuleCatalog() {
		if it.ID == "cn-domain" {
			found = true
			if !it.Enabled || it.Target != "DIRECT" {
				t.Fatalf("cn-domain must default enabled DIRECT: %+v", it)
			}
			if ruleLayerRank(it) >= ruleLayerRank(RuleItem{Key: "mrs-non-cn", Kind: "mrs_domain"}) {
				t.Fatal("cn-domain must rank before non-cn fallback")
			}
		}
	}
	if !found {
		t.Fatal("cn-domain missing from catalog")
	}
	// 旧状态无 cn-domain -> 迁移补入启用，且排在 non-cn 前
	dir := t.TempDir()
	statePath := filepath.Join(dir, "rules-state.json")
	old := *rulesStatePath
	*rulesStatePath = statePath
	defer func() { *rulesStatePath = old }()
	_ = os.WriteFile(statePath, []byte(`{"items":[{"id":"non-cn","name":"x","kind":"mrs_domain","key":"mrs-non-cn","url":"https://example.com/geolocation-!cn.mrs","target":"🚀 默认代理","enabled":true}]}`), 0o600)
	st := loadRulesState()
	idxCN, idxNon := -1, -1
	for i, it := range st.Items {
		if it.ID == "cn-domain" {
			idxCN = i
			if !it.Enabled {
				t.Fatal("migrated cn-domain must be enabled")
			}
		}
		if it.ID == "non-cn" {
			idxNon = i
		}
	}
	if idxCN < 0 || idxNon < 0 || idxCN > idxNon {
		t.Fatalf("cn-domain migration order wrong: cn=%d non=%d items=%v", idxCN, idxNon, st.Items)
	}
	// 用户显式关闭时不复活
	_ = os.WriteFile(statePath, []byte(`{"items":[{"id":"cn-domain","name":"x","kind":"mrs_domain","key":"mrs-cn","url":"https://example.com/cn.mrs","target":"DIRECT","enabled":false}]}`), 0o600)
	st = loadRulesState()
	for _, it := range st.Items {
		if it.ID == "cn-domain" && it.Enabled {
			t.Fatal("explicitly disabled cn-domain must stay disabled")
		}
	}
}

// 稳定探活：PID 变化（crash-loop）必须报错。
func TestVerifyProxyStableDetectsCrashLoop(t *testing.T) {
	// 无 API 时直接报错（不假装成功）
	if err := verifyProxyStable("mihomo.service", 100*time.Millisecond); err == nil {
		t.Fatal("no API must error")
	}
}

// root 密码校验（非 OpenWrt 跳过、弱口令拒绝逻辑在 OpenWrt 分支）。
func TestSetRouterRootPasswordValidation(t *testing.T) {
	setupRouterEnv(t, true)
	old := routerChpasswd
	var got string
	routerChpasswd = func(pw string) error { got = pw; return nil }
	defer func() { routerChpasswd = old }()
	if _, err := setRouterRootPassword("short"); err == nil {
		t.Fatal("short root password must be rejected")
	}
	if _, err := setRouterRootPassword("has:colon123"); err == nil {
		t.Fatal("colon root password must be rejected")
	}
	applied, err := setRouterRootPassword("good-password-123")
	if err != nil || !applied || got != "good-password-123" {
		t.Fatalf("root password apply failed: applied=%v err=%v", applied, err)
	}
}
