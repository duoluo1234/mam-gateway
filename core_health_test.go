package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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

// syncCNDomainRuleToConfig 只插入 GEOSITE,cn，不覆盖导入的自定义规则。
func TestSyncCNDomainInsertOnly(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "rules-state.json")
	old := *rulesStatePath
	*rulesStatePath = statePath
	defer func() { *rulesStatePath = old }()
	_ = os.WriteFile(statePath, []byte(`{"items":[{"id":"cn-domain","name":"x","kind":"mrs_domain","key":"mrs-cn","url":"https://example.com/cn.mrs","target":"DIRECT","enabled":true}]}`), 0o600)
	cfg := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfg, []byte("rules:\n  - DOMAIN-SUFFIX,example.com,DIRECT\n  - RULE-SET,mrs-cn-ip,DIRECT,no-resolve\n  - GEOIP,CN,DIRECT,no-resolve\n  - MATCH,🐟 漏网之鱼\n"), 0o600)
	if err := syncCNDomainRuleToConfig(cfg); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(cfg)
	s := string(raw)
	if !strings.Contains(s, "- GEOSITE,cn,DIRECT\n  - GEOIP,CN,DIRECT") {
		t.Fatalf("GEOSITE cn must insert before GEOIP CN:\n%s", s)
	}
	if !strings.Contains(s, "DOMAIN-SUFFIX,example.com,DIRECT") {
		t.Fatal("custom rule must be preserved")
	}
	// 幂等：再跑不重复插入
	if err := syncCNDomainRuleToConfig(cfg); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(cfg)
	if strings.Count(string(raw), "GEOSITE,cn,DIRECT") != 1 {
		t.Fatal("must be idempotent")
	}
}
