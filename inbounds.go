package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var inboundsStatePath = flag.String("inbounds-state", "/etc/mihomo/inbounds-state.json", "custom inbounds state file path")

const inboundCertDir = "/etc/mihomo/certs"

type InboundItem struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Protocol       string `json:"protocol"` // "shadowsocks" | "trojan" | "vless" | "vless-ws" | "vless-reality" | "anytls" | "mixed"
	Listen         string `json:"listen"`   // "0.0.0.0" | "::" | "127.0.0.1"
	Port           int    `json:"port"`
	Cipher         string `json:"cipher,omitempty"` // for shadowsocks
	Username       string `json:"username,omitempty"`
	Secret         string `json:"secret,omitempty"` // password or UUID (masked in list response)
	SNI            string `json:"sni,omitempty"`
	WSPath         string `json:"ws_path,omitempty"`
	TLS            bool   `json:"tls,omitempty"`
	CertPath       string `json:"cert_path,omitempty"`
	KeyPath        string `json:"key_path,omitempty"`
	PrivateKey     string `json:"private_key,omitempty"` // REALITY X25519 private key (masked in list response)
	PublicKey      string `json:"public_key,omitempty"`  // REALITY X25519 public key
	ShortID        string `json:"short_id,omitempty"`    // REALITY short-id (hex)
	Flow           string `json:"flow,omitempty"`        // e.g. xtls-rprx-vision
	Dest           string `json:"dest,omitempty"`        // REALITY handshake dest, e.g. www.apple.com:443
	MuxEnabled     bool   `json:"mux_enabled,omitempty"`
	BrutalEnabled  bool   `json:"brutal_enabled,omitempty"`
	BrutalUpMbps   int    `json:"brutal_up_mbps,omitempty"`
	BrutalDownMbps int    `json:"brutal_down_mbps,omitempty"`
	Enabled        bool   `json:"enabled"`
}

type InboundLinkedRule struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Target  string `json:"target"`
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
	Pinned  bool   `json:"pinned,omitempty"`
}

func inboundSupportsMux(protocol string) bool {
	switch protocol {
	case "shadowsocks", "trojan", "vless", "vless-ws", "vless-reality":
		return true
	}
	return false
}

func normalizeBrutalRates(up, down int) (int, int) {
	if up <= 0 {
		up = 100
	}
	if up > 10000 {
		up = 10000
	}
	if down <= 0 {
		down = 100
	}
	if down > 10000 {
		down = 10000
	}
	return up, down
}

var detectKernelTCPBrutal = func() (bool, string) {
	if b, err := os.ReadFile("/proc/sys/net/ipv4/tcp_available_congestion_control"); err == nil {
		raw := strings.TrimSpace(string(b))
		for _, f := range strings.Fields(raw) {
			if f == "brutal" {
				return true, "内核已加载 tcp-brutal 模块（可用算法：" + raw + "）"
			}
		}
		if _, err := os.Stat("/sys/module/brutal"); err == nil {
			return true, "内核已加载 brutal 模块"
		}
		return false, "当前内核未加载 tcp-brutal（当前可用：" + raw + "）"
	}
	if _, err := os.Stat("/sys/module/brutal"); err == nil {
		return true, "内核已加载 brutal 模块"
	}
	return false, "当前系统未检测到 tcp-brutal 内核模块"
}

func collectInboundLinkedRules(items []InboundItem, rs RulesState) map[string][]InboundLinkedRule {
	out := make(map[string][]InboundLinkedRule, len(items))
	if len(items) == 0 || len(rs.Items) == 0 {
		return out
	}
	aliasToID := make(map[string]string, len(items)*4)
	for _, it := range items {
		k := sanitizeKey(it.ID)
		if k != "" {
			aliasToID[strings.ToLower(k)] = it.ID
			aliasToID[strings.ToLower("home-"+k)] = it.ID
		}
		aliasToID[strings.ToLower(strings.TrimSpace(it.ID))] = it.ID
		aliasToID[strings.ToLower("home-"+strings.TrimSpace(it.ID))] = it.ID
		if nm := strings.ToLower(strings.TrimSpace(it.Name)); nm != "" {
			aliasToID[nm] = it.ID
		}
	}
	for _, r := range rs.Items {
		if r.Kind != "custom" {
			continue
		}
		parts := strings.Split(r.Key, ",")
		if len(parts) < 2 {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(parts[0]), "IN-NAME") {
			continue
		}
		val := strings.ToLower(strings.TrimSpace(parts[1]))
		if inbID, ok := aliasToID[val]; ok {
			out[inbID] = append(out[inbID], InboundLinkedRule{
				ID:      r.ID,
				Name:    r.Name,
				Target:  r.Target,
				Key:     r.Key,
				Enabled: r.Enabled,
				Pinned:  r.Pinned,
			})
		}
	}
	return out
}

type InboundsState struct {
	Items []InboundItem `json:"items"`
}

var inboundsMu sync.Mutex

func loadInboundsState() InboundsState {
	inboundsMu.Lock()
	defer inboundsMu.Unlock()
	if b, err := os.ReadFile(*inboundsStatePath); err == nil {
		var st InboundsState
		if json.Unmarshal(b, &st) == nil {
			return st
		}
	}
	return InboundsState{Items: []InboundItem{}}
}

func saveInboundsStateFile(st InboundsState) error {
	if err := os.MkdirAll(filepath.Dir(*inboundsStatePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(*inboundsStatePath, b, 0o600)
}

func genRandomSecret(protocol, cipher string) string {
	switch protocol {
	case "vless", "vless-ws", "vless-reality":
		var u [16]byte
		_, _ = rand.Read(u[:])
		u[6] = (u[6] & 0x0f) | 0x40
		u[8] = (u[8] & 0x3f) | 0x80
		return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", u[0:4], u[4:6], u[6:8], u[8:10], u[10:16])
	case "shadowsocks":
		if strings.HasPrefix(cipher, "2022-blake3-aes-128") {
			b := make([]byte, 16)
			_, _ = rand.Read(b)
			return base64.StdEncoding.EncodeToString(b)
		}
		if strings.HasPrefix(cipher, "2022-blake3-") {
			b := make([]byte, 32)
			_, _ = rand.Read(b)
			return base64.StdEncoding.EncodeToString(b)
		}
	}
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func generateRealityKeyPair() (privB64, pubB64 string, err error) {
	key, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	privB64 = base64.RawURLEncoding.EncodeToString(key.Bytes())
	pubB64 = base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	return privB64, pubB64, nil
}

func generateRealityShortID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func parseRealityHandshake(sni, dest string) (host string, port int) {
	sni = strings.TrimSpace(sni)
	if sni == "" {
		sni = "www.apple.com"
	}
	dest = strings.TrimSpace(dest)
	if dest == "" {
		return sni, 443
	}
	if idx := strings.LastIndex(dest, ":"); idx > 0 {
		h := strings.TrimSpace(dest[:idx])
		if p, err := strconv.Atoi(strings.TrimSpace(dest[idx+1:])); err == nil && p >= 1 && p <= 65535 {
			if h != "" {
				return h, p
			}
		}
	}
	return dest, 443
}

func ensureSelfSignedCert(id, sni string) (string, string, error) {
	if err := os.MkdirAll(inboundCertDir, 0o700); err != nil {
		return "", "", err
	}
	safeID := sanitizeKey(id)
	if safeID == "" {
		safeID = "default"
	}
	certPath := filepath.Join(inboundCertDir, safeID+".crt")
	keyPath := filepath.Join(inboundCertDir, safeID+".key")
	if _, err1 := os.Stat(certPath); err1 == nil {
		if _, err2 := os.Stat(keyPath); err2 == nil {
			return certPath, keyPath, nil
		}
	}
	cn := strings.TrimSpace(sni)
	if cn == "" {
		cn = "home.mam.local"
	}
	out, err := exec.Command("openssl", "req", "-x509", "-newkey", "ec",
		"-pkeyopt", "ec_paramgen_curve:prime256v1",
		"-keyout", keyPath, "-out", certPath,
		"-days", "3650", "-nodes",
		"-subj", "/CN="+cn).CombinedOutput()
	if err != nil {
		return "", "", fmt.Errorf("生成自签 TLS 证书失败: %s", strings.TrimSpace(string(out)))
	}
	_ = os.Chmod(keyPath, 0o600)
	return certPath, keyPath, nil
}

func buildMihomoListenersYAML(st InboundsState) string {
	var enabled []InboundItem
	for _, it := range st.Items {
		if it.Enabled && it.Port >= 1 && it.Port <= 65535 {
			enabled = append(enabled, it)
		}
	}
	dnsBindings := mosdnsSocksBindings(loadMosDNSConfig())
	dpCfg := loadDataPlaneConfig()
	needTProxy := dpCfg.Mode == "tproxy"
	if len(enabled) == 0 && len(dnsBindings) == 0 && !needTProxy {
		return ""
	}
	var b strings.Builder
	b.WriteString("listeners:\n")
	if needTProxy {
		b.WriteString("  - name: \"mam-tproxy-in\"\n")
		b.WriteString("    type: tproxy\n")
		b.WriteString(fmt.Sprintf("    port: %d\n", dpCfg.TProxyPort))
		b.WriteString("    listen: \"127.0.0.1\"\n")
		b.WriteString("    udp: true\n")
		if dpCfg.EnableIPv6 {
			b.WriteString("  - name: \"mam-tproxy-in6\"\n")
			b.WriteString("    type: tproxy\n")
			b.WriteString(fmt.Sprintf("    port: %d\n", tproxyIPv6Port(dpCfg)))
			b.WriteString("    listen: \"::1\"\n")
			b.WriteString("    udp: true\n")
		}
	}
	for _, db := range dnsBindings {
		b.WriteString(fmt.Sprintf("  - name: %q\n", db.Tag))
		b.WriteString("    type: socks\n")
		b.WriteString(fmt.Sprintf("    port: %d\n", db.Port))
		b.WriteString("    listen: \"127.0.0.1\"\n")
		b.WriteString(fmt.Sprintf("    proxy: %q\n", db.ProxyNode))
		b.WriteString("    udp: true\n")
	}
	for _, it := range enabled {
		listen := it.Listen
		if listen == "" {
			listen = "0.0.0.0"
		}
		// 存量/导入的无凭据 mixed 严禁开放监听：头部 listen 直接收紧为回环。
		// 切勿在分支里再追加 type:/listen:，会生成重复键的非法 YAML 被 Mihomo 拒绝。
		mixedNoCred := it.Protocol == "mixed" &&
			(strings.TrimSpace(it.Username) == "" || strings.TrimSpace(it.Secret) == "")
		if mixedNoCred {
			listen = "127.0.0.1"
		}
		name := sanitizeKey(it.ID)
		if name == "" {
			name = fmt.Sprintf("inb-%d", it.Port)
		}
		b.WriteString(fmt.Sprintf("  - name: %q\n", name))
		if it.Protocol != "vless-ws" && it.Protocol != "vless-reality" {
			b.WriteString(fmt.Sprintf("    type: %q\n", it.Protocol))
		}
		b.WriteString(fmt.Sprintf("    port: %d\n", it.Port))
		b.WriteString(fmt.Sprintf("    listen: %q\n", listen))
		switch it.Protocol {
		case "shadowsocks":
			cipher := it.Cipher
			if cipher == "" {
				cipher = "aes-256-gcm"
			}
			b.WriteString(fmt.Sprintf("    cipher: %q\n", cipher))
			b.WriteString(fmt.Sprintf("    password: %q\n", it.Secret))
			b.WriteString("    udp: true\n")
		case "trojan":
			b.WriteString("    users:\n")
			b.WriteString(fmt.Sprintf("      - username: home\n        password: %q\n", it.Secret))
			b.WriteString(fmt.Sprintf("    certificate: %q\n", it.CertPath))
			b.WriteString(fmt.Sprintf("    private-key: %q\n", it.KeyPath))
		case "vless":
			b.WriteString("    users:\n")
			b.WriteString(fmt.Sprintf("      - username: home\n        uuid: %q\n", it.Secret))
			b.WriteString(fmt.Sprintf("    certificate: %q\n", it.CertPath))
			b.WriteString(fmt.Sprintf("    private-key: %q\n", it.KeyPath))
		case "vless-ws":
			wsPath := it.WSPath
			if wsPath == "" {
				wsPath = "/ws"
			}
			b.WriteString("    type: vless\n")
			b.WriteString(fmt.Sprintf("    ws-path: %q\n", wsPath))
			b.WriteString("    users:\n")
			b.WriteString(fmt.Sprintf("      - username: home\n        uuid: %q\n", it.Secret))
			if it.TLS && it.CertPath != "" && it.KeyPath != "" {
				b.WriteString(fmt.Sprintf("    certificate: %q\n", it.CertPath))
				b.WriteString(fmt.Sprintf("    private-key: %q\n", it.KeyPath))
			} else {
				b.WriteString("    allow-insecure: true\n")
			}
		case "vless-reality":
			sni := strings.TrimSpace(it.SNI)
			if sni == "" {
				sni = "www.apple.com"
			}
			hHost, hPort := parseRealityHandshake(sni, it.Dest)
			flow := strings.TrimSpace(it.Flow)
			if flow == "" && !it.MuxEnabled {
				flow = "xtls-rprx-vision"
			}
			if it.MuxEnabled {
				flow = ""
			}
			b.WriteString("    type: vless\n")
			b.WriteString("    users:\n")
			if flow != "" {
				b.WriteString(fmt.Sprintf("      - username: home\n        uuid: %q\n        flow: %q\n", it.Secret, flow))
			} else {
				b.WriteString(fmt.Sprintf("      - username: home\n        uuid: %q\n", it.Secret))
			}
			b.WriteString("    reality-config:\n")
			b.WriteString(fmt.Sprintf("      dest: %q\n", fmt.Sprintf("%s:%d", hHost, hPort)))
			b.WriteString(fmt.Sprintf("      private-key: %q\n", it.PrivateKey))
			b.WriteString("      short-id:\n")
			b.WriteString(fmt.Sprintf("        - %q\n", it.ShortID))
			b.WriteString("      server-names:\n")
			b.WriteString(fmt.Sprintf("        - %q\n", sni))
		case "anytls":
			b.WriteString("    users:\n")
			b.WriteString(fmt.Sprintf("      home: %q\n", it.Secret))
			b.WriteString(fmt.Sprintf("    certificate: %q\n", it.CertPath))
			b.WriteString(fmt.Sprintf("    private-key: %q\n", it.KeyPath))
		case "mixed":
			if !mixedNoCred {
				b.WriteString("    users:\n")
				b.WriteString(fmt.Sprintf("      - username: %q\n        password: %q\n", it.Username, it.Secret))
			}
			// mixedNoCred 时不写 users，listen 已在头部收紧为 127.0.0.1
		}
		if it.MuxEnabled && inboundSupportsMux(it.Protocol) {
			b.WriteString("    smux:\n")
			b.WriteString("      enabled: true\n")
			if it.BrutalEnabled {
				if ok, _ := detectKernelTCPBrutal(); ok {
					up, down := normalizeBrutalRates(it.BrutalUpMbps, it.BrutalDownMbps)
					b.WriteString("      brutal-opts:\n")
					b.WriteString("        enabled: true\n")
					b.WriteString(fmt.Sprintf("        up: %d\n", up))
					b.WriteString(fmt.Sprintf("        down: %d\n", down))
				}
			}
		}
	}
	return b.String()
}

func replaceListenersSectionInConfig(cfgText string, st InboundsState) string {
	const beginMark = "# LDM-LISTENERS-BEGIN"
	const endMark = "# LDM-LISTENERS-END"

	// Remove existing managed listeners block if present
	if bIdx := strings.Index(cfgText, beginMark); bIdx >= 0 {
		if eIdx := strings.Index(cfgText[bIdx:], endMark); eIdx >= 0 {
			after := bIdx + eIdx + len(endMark)
			if after < len(cfgText) && cfgText[after] == '\n' {
				after++
			}
			cfgText = cfgText[:bIdx] + cfgText[after:]
		}
	}

	block := buildMihomoListenersYAML(st)
	if block == "" {
		return cfgText
	}
	wrapped := beginMark + "\n" + block + endMark + "\n\n"
	// 锚点须识别引号键（"proxy-providers":），且只认顶层键，避免插进嵌套段
	lines := strings.Split(cfgText, "\n")
	for _, anchor := range []string{"proxy-providers", "proxy-groups"} {
		if start, _, _ := topLevelSectionRange(lines, anchor); start >= 0 {
			out := append([]string{}, lines[:start]...)
			out = append(out, strings.Split(strings.TrimSuffix(wrapped, "\n"), "\n")...)
			out = append(out, lines[start:]...)
			return strings.Join(out, "\n")
		}
	}
	return cfgText + "\n" + wrapped
}

func syncMosDNSSocksListenersToProxy() {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return
	}
	st := loadInboundsState()
	next := replaceListenersSectionInConfig(string(raw), st)
	if next == string(raw) {
		return
	}
	_ = applyConfigWithRollback(next)
}

func buildSingBoxCustomInbounds() []map[string]any {
	st := loadInboundsState()
	var out []map[string]any
	for _, db := range mosdnsSocksBindings(loadMosDNSConfig()) {
		out = append(out, map[string]any{
			"type":        "socks",
			"tag":         db.Tag,
			"listen":      "127.0.0.1",
			"listen_port": db.Port,
		})
	}
	for _, it := range st.Items {
		if !it.Enabled || it.Port <= 0 {
			continue
		}
		listen := it.Listen
		if listen == "" || listen == "0.0.0.0" {
			listen = "0.0.0.0"
		}
		tag := "home-" + sanitizeKey(it.ID)
		attachSingBoxMux := func(inb map[string]any) {
			if !it.MuxEnabled || !inboundSupportsMux(it.Protocol) {
				return
			}
			mux := map[string]any{
				"enabled": true,
				"padding": true,
			}
			if it.BrutalEnabled {
				if ok, _ := detectKernelTCPBrutal(); ok {
					up, down := normalizeBrutalRates(it.BrutalUpMbps, it.BrutalDownMbps)
					mux["brutal"] = map[string]any{
						"enabled":   true,
						"up_mbps":   up,
						"down_mbps": down,
					}
				}
			}
			inb["multiplex"] = mux
		}
		switch it.Protocol {
		case "shadowsocks":
			cipher := it.Cipher
			if cipher == "" {
				cipher = "aes-256-gcm"
			}
			inb := map[string]any{
				"type":        "shadowsocks",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"method":      cipher,
				"password":    it.Secret,
			}
			attachSingBoxMux(inb)
			out = append(out, inb)
		case "trojan":
			inb := map[string]any{
				"type":        "trojan",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"users":       []map[string]any{{"name": "home", "password": it.Secret}},
				"tls": map[string]any{
					"enabled":          true,
					"server_name":      it.SNI,
					"certificate_path": it.CertPath,
					"key_path":         it.KeyPath,
				},
			}
			attachSingBoxMux(inb)
			out = append(out, inb)
		case "vless":
			inb := map[string]any{
				"type":        "vless",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"users":       []map[string]any{{"name": "home", "uuid": it.Secret}},
				"tls": map[string]any{
					"enabled":          true,
					"server_name":      it.SNI,
					"certificate_path": it.CertPath,
					"key_path":         it.KeyPath,
				},
			}
			attachSingBoxMux(inb)
			out = append(out, inb)
		case "vless-ws":
			wsPath := it.WSPath
			if wsPath == "" {
				wsPath = "/ws"
			}
			inb := map[string]any{
				"type":        "vless",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"users":       []map[string]any{{"name": "home", "uuid": it.Secret}},
				"transport":   map[string]any{"type": "ws", "path": wsPath},
			}
			if it.TLS && it.CertPath != "" && it.KeyPath != "" {
				inb["tls"] = map[string]any{
					"enabled":          true,
					"server_name":      it.SNI,
					"certificate_path": it.CertPath,
					"key_path":         it.KeyPath,
				}
			}
			attachSingBoxMux(inb)
			out = append(out, inb)
		case "vless-reality":
			sni := strings.TrimSpace(it.SNI)
			if sni == "" {
				sni = "www.apple.com"
			}
			hHost, hPort := parseRealityHandshake(sni, it.Dest)
			flow := strings.TrimSpace(it.Flow)
			if flow == "" && !it.MuxEnabled {
				flow = "xtls-rprx-vision"
			}
			if it.MuxEnabled {
				flow = ""
			}
			userObj := map[string]any{"name": "home", "uuid": it.Secret}
			if flow != "" {
				userObj["flow"] = flow
			}
			inb := map[string]any{
				"type":        "vless",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"users":       []map[string]any{userObj},
				"tls": map[string]any{
					"enabled":     true,
					"server_name": sni,
					"reality": map[string]any{
						"enabled":     true,
						"handshake":   map[string]any{"server": hHost, "server_port": hPort},
						"private_key": it.PrivateKey,
						"short_id":    []string{it.ShortID},
					},
				},
			}
			attachSingBoxMux(inb)
			out = append(out, inb)
		case "anytls":
			out = append(out, map[string]any{
				"type":        "anytls",
				"tag":         tag,
				"listen":      listen,
				"listen_port": it.Port,
				"users":       []map[string]any{{"name": "home", "password": it.Secret}},
				"tls": map[string]any{
					"enabled":          true,
					"server_name":      it.SNI,
					"certificate_path": it.CertPath,
					"key_path":         it.KeyPath,
				},
			})
		case "mixed":
			effectiveListen := listen
			inb := map[string]any{
				"type":        "mixed",
				"tag":         tag,
				"listen":      effectiveListen,
				"listen_port": it.Port,
			}
			if strings.TrimSpace(it.Username) != "" && strings.TrimSpace(it.Secret) != "" {
				inb["users"] = []map[string]any{{"username": it.Username, "password": it.Secret}}
			} else {
				// 存量/导入的无凭据 mixed 严禁开放 0.0.0.0 监听，强制收紧为仅本机回环
				inb["listen"] = "127.0.0.1"
			}
			out = append(out, inb)
		}
	}
	return out
}

func maskSecret(s string) string {
	if len(s) <= 6 {
		if s == "" {
			return ""
		}
		return "••••••"
	}
	return s[:3] + "••••••" + s[len(s)-3:]
}

func validateInboundPortConflict(st InboundsState, skipID string, port int) error {
	reserved := map[int]string{22: "SSH", 53: "MosDNS", 7874: "Fake-IP DNS", 7890: "Mixed 代理", 9090: "Clash API", 9099: "MosDNS API"}
	if pp := parseListenPortFromFlag(); pp > 0 {
		reserved[pp] = "m@m 面板"
	} else {
		reserved[80] = "m@m 面板"
	}
	if name, ok := reserved[port]; ok {
		return fmt.Errorf("端口 %d 已被系统服务「%s」占用，请更换其他端口（如 10443 / 20880）", port, name)
	}
	if dpCfg := loadDataPlaneConfig(); dpCfg.Mode == "tproxy" {
		if port == dpCfg.TProxyPort || (dpCfg.EnableIPv6 && port == tproxyIPv6Port(dpCfg)) {
			return fmt.Errorf("端口 %d 已被 TPROXY 数据面占用，请更换其他端口", port)
		}
	}
	if wgSt := loadWGState(); wgSt.Enabled && wgSt.Port == port {
		return fmt.Errorf("端口 %d 已被 WireGuard 回家服务占用，请更换其他端口", port)
	}
	externalAccessMu.RLock()
	stuns := loadExternalAccessState().STUNTunnels
	externalAccessMu.RUnlock()
	for _, stn := range stuns {
		if stn.Enabled && stn.ListenPort == port {
			return fmt.Errorf("端口 %d 已被 STUN 穿透「%s」占用，请更换其他端口", port, stn.Name)
		}
	}
	for _, ec := range loadECMPState().Items {
		if ec.Enabled && ec.LocalPort == port {
			return fmt.Errorf("端口 %d 已被 ECMP 本地监听「%s」占用，请更换其他端口", port, ec.Name)
		}
	}
	for _, it := range st.Items {
		if it.ID != skipID && it.Port == port {
			return fmt.Errorf("端口 %d 已被入站「%s」占用", port, it.Name)
		}
	}
	return nil
}

func applyInboundsAndSave(st InboundsState) error {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	raw, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return err
	}
	prevState, prevErr := os.ReadFile(*inboundsStatePath)
	next := replaceListenersSectionInConfig(string(raw), st)
	if err := saveInboundsStateFile(st); err != nil {
		return err
	}
	if err := applyConfigWithRollback(next); err != nil {
		if prevErr == nil {
			_ = atomicWriteFile(*inboundsStatePath, prevState, 0o600)
		} else {
			_ = os.Remove(*inboundsStatePath)
		}
		return err
	}
	return nil
}

func validateInboundSafeFields(body InboundItem) error {
	for _, fld := range []string{
		body.Name, body.Listen, body.Username, body.Secret, body.SNI,
		body.Flow, body.WSPath, body.Cipher, body.CertPath, body.KeyPath,
		body.PrivateKey, body.ShortID, body.Dest,
	} {
		if hasUnsafeLineChars(fld) || strings.ContainsAny(fld, "\"\\") {
			return fmt.Errorf("入站配置字段包含非法控制符、换行符、引号或反斜杠")
		}
	}
	return nil
}

func handleInbounds(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/inbounds")
	sub = strings.TrimPrefix(sub, "/")

	// GET /api/mam/inbounds/activity
	if sub == "activity" && r.Method == http.MethodGet {
		resp := collectInboundActivitySnapshot()
		writeJSON(w, 200, resp)
		return
	}

	// DELETE /api/mam/inbounds/activity (close all active non-TUN inbound connections, or by inbound_id)
	if sub == "activity" && r.Method == http.MethodDelete {
		inbID := strings.TrimSpace(r.URL.Query().Get("inbound_id"))
		var closed, failed int
		if inbID != "" {
			closed, failed = closeActiveInboundConnsByChannel(inbID)
		} else {
			closed, failed = closeAllActiveInboundConns()
		}
		writeJSON(w, 200, map[string]any{"ok": true, "closed": closed, "failed": failed})
		return
	}

	// GET /api/mam/inbounds
	if sub == "" && r.Method == http.MethodGet {
		st := loadInboundsState()
		masked := make([]InboundItem, 0, len(st.Items))
		for _, it := range st.Items {
			cp := it
			cp.Secret = maskSecret(it.Secret)
			cp.PrivateKey = maskSecret(it.PrivateKey)
			masked = append(masked, cp)
		}
		brutalAvail, brutalDetail := detectKernelTCPBrutal()
		linkedRules := collectInboundLinkedRules(st.Items, loadRulesState())
		writeJSON(w, 200, map[string]any{
			"ok":           true,
			"items":        masked,
			"linked_rules": linkedRules,
			"tcp_brutal": map[string]any{
				"available": brutalAvail,
				"detail":    brutalDetail,
			},
			"native": []map[string]any{
				{"name": "透明网关 TUN", "protocol": "tun", "listen": "utun", "port": 0, "desc": "接管 198.18.0.0/15 Fake-IP · MTU " + readUtunMTU()},
				{"name": "MosDNS 服务", "protocol": "dns", "listen": "[::]", "port": 53, "desc": "全屋主 DNS 入口"},
				{"name": "Mixed 混合代理", "protocol": "mixed", "listen": "*", "port": 7890, "desc": "局域网 HTTP / SOCKS5 代理端口"},
			},
		})
		return
	}

	// POST /api/mam/inbounds (create)
	if sub == "" && r.Method == http.MethodPost {
		var body InboundItem
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		body.Name = strings.TrimSpace(body.Name)
		body.Protocol = strings.ToLower(strings.TrimSpace(body.Protocol))
		if body.Name == "" {
			body.Name = "回家通道"
		}
		if body.Protocol != "shadowsocks" && body.Protocol != "trojan" && body.Protocol != "vless" && body.Protocol != "vless-ws" && body.Protocol != "vless-reality" && body.Protocol != "anytls" && body.Protocol != "mixed" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "不支持的协议类型"})
			return
		}
		if !inboundSupportsMux(body.Protocol) {
			body.MuxEnabled = false
			body.BrutalEnabled = false
		}
		if body.BrutalEnabled {
			body.MuxEnabled = true
			if ok, detail := detectKernelTCPBrutal(); !ok {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "无法启用 TCP Brutal：" + detail + "。请先在宿主机安装并加载 tcp-brutal 内核模块"})
				return
			}
			body.BrutalUpMbps, body.BrutalDownMbps = normalizeBrutalRates(body.BrutalUpMbps, body.BrutalDownMbps)
		} else {
			body.BrutalUpMbps = 0
			body.BrutalDownMbps = 0
		}
		if body.Port < 1 || body.Port > 65535 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "端口需在 1–65535 之间"})
			return
		}
		if body.Listen == "" {
			body.Listen = "0.0.0.0"
		}
		if err := validateInboundSafeFields(body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		st := loadInboundsState()
		if err := validateInboundPortConflict(st, "", body.Port); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		if body.ID == "" {
			b := make([]byte, 4)
			_, _ = rand.Read(b)
			body.ID = "inb-" + hex.EncodeToString(b)
		}
		if body.Protocol == "shadowsocks" && body.Cipher == "" {
			body.Cipher = "aes-256-gcm"
		}
		if body.Protocol == "mixed" {
			body.Username = strings.TrimSpace(body.Username)
			body.Secret = strings.TrimSpace(body.Secret)
			if body.Username == "" {
				ub := make([]byte, 4)
				_, _ = rand.Read(ub)
				body.Username = "mam-" + hex.EncodeToString(ub)
			}
			if body.Secret == "" {
				body.Secret = genRandomSecret("trojan", "")
			}
		} else if body.Secret == "" {
			body.Secret = genRandomSecret(body.Protocol, body.Cipher)
		}
		if body.Protocol == "vless-ws" {
			body.WSPath = strings.TrimSpace(body.WSPath)
			if body.WSPath == "" {
				body.WSPath = "/ws"
			}
			if !strings.HasPrefix(body.WSPath, "/") {
				body.WSPath = "/" + body.WSPath
			}
		}
		if body.Protocol == "vless-reality" {
			body.SNI = strings.TrimSpace(body.SNI)
			if body.SNI == "" {
				body.SNI = "www.apple.com"
			}
			body.Flow = strings.TrimSpace(body.Flow)
			if body.MuxEnabled {
				body.Flow = ""
			} else if body.Flow == "" {
				body.Flow = "xtls-rprx-vision"
			}
			hHost, hPort := parseRealityHandshake(body.SNI, body.Dest)
			body.Dest = fmt.Sprintf("%s:%d", hHost, hPort)
			if body.PrivateKey == "" || body.PublicKey == "" {
				priv, pub, err := generateRealityKeyPair()
				if err != nil {
					writeJSON(w, 500, map[string]any{"ok": false, "error": "生成 REALITY X25519 密钥对失败: " + err.Error()})
					return
				}
				body.PrivateKey, body.PublicKey = priv, pub
			}
			body.ShortID = strings.ToLower(strings.TrimSpace(body.ShortID))
			if body.ShortID == "" {
				body.ShortID = generateRealityShortID()
			}
		}
		if body.Protocol == "trojan" || body.Protocol == "vless" || body.Protocol == "anytls" || (body.Protocol == "vless-ws" && body.TLS) {
			if body.CertPath == "" || body.KeyPath == "" {
				c, k, err := ensureSelfSignedCert(body.ID, body.SNI)
				if err != nil {
					writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
					return
				}
				body.CertPath, body.KeyPath = c, k
			}
		}
		st.Items = append(st.Items, body)
		if err := applyInboundsAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		body.Secret = maskSecret(body.Secret)
		body.PrivateKey = maskSecret(body.PrivateKey)
		writeJSON(w, 200, map[string]any{"ok": true, "item": body})
		return
	}

	// POST /api/mam/inbounds/{id}/export
	if strings.HasSuffix(sub, "/export") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(sub, "/export")
		var req struct {
			Host     string `json:"host"`
			ExtPort  int    `json:"ext_port"`
			HomeCIDR string `json:"home_cidr"`
			Mode     string `json:"mode"` // "home_only" | "home_proxy"
			STUNID   string `json:"stun_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		st := loadInboundsState()
		var target *InboundItem
		for i := range st.Items {
			if st.Items[i].ID == id {
				target = &st.Items[i]
				break
			}
		}
		if target == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "入站不存在"})
			return
		}
		host := strings.TrimSpace(req.Host)
		if host == "" {
			host = "your-ddns.example.com"
		}
		port := req.ExtPort
		if port <= 0 || port > 65535 {
			port = target.Port
		}
		cidr := strings.TrimSpace(req.HomeCIDR)
		if cidr == "" {
			cidr = "192.168.0.0/24"
		}
		mode := req.Mode
		if mode != "home_proxy" {
			mode = "home_only"
		}
		stunLinked := false
		var stunInfo map[string]any
		if stunID := strings.TrimSpace(req.STUNID); stunID != "" {
			externalAccessMu.RLock()
			extState := loadExternalAccessState()
			externalAccessMu.RUnlock()
			var stunRule *STUNTunnelRule
			for i := range extState.STUNTunnels {
				if extState.STUNTunnels[i].ID == stunID {
					stunRule = &extState.STUNTunnels[i]
					break
				}
			}
			if stunRule == nil {
				writeJSON(w, 404, map[string]any{"ok": false, "error": "STUN 规则不存在"})
				return
			}
			if !stunRuleMatchesInbound(*stunRule, *target) {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "STUN 规则未转发到当前入站端口（需要 TCP 且内网目标端口一致）"})
				return
			}
			stunStatus, ok := collectSTUNStats()[stunID]
			if !ok {
				writeJSON(w, 409, map[string]any{"ok": false, "code": "stun_not_ready", "error": "STUN 尚未获得公网映射地址，请确认穿透规则已启用并打洞成功"})
				return
			}
			stunHost, stunPort, serr := resolveSTUNExportEndpoint(*stunRule, stunStatus, extState.DDNS)
			if serr != nil {
				writeJSON(w, 409, map[string]any{"ok": false, "code": "stun_not_ready", "error": serr.Error()})
				return
			}
			host = stunHost
			port = stunPort
			stunLinked = true
			stunInfo = map[string]any{
				"id":          stunRule.ID,
				"name":        stunRule.Name,
				"public_ip":   stunStatus.PublicIP,
				"public_port": stunStatus.PublicPort,
				"host":        host,
			}
		}
		shareURI, clashYAML, singJSON := buildHomeExportConfigs(*target, host, port, cidr, mode)
		v2RulesCompact, v2RulesPretty := buildV2RayNGRoutingRuleset(cidr, mode)
		resp := map[string]any{
			"ok":                   true,
			"name":                 target.Name,
			"protocol":             target.Protocol,
			"share_uri":            shareURI,
			"qr_svg":               renderLocalQRSVG(shareURI),
			"v2rayng_rules_json":   v2RulesPretty,
			"v2rayng_rules_qr_svg": renderLocalQRSVG(v2RulesCompact),
			"clash_yaml":           clashYAML,
			"sing_json":            singJSON,
			"host":                 host,
			"ext_port":             port,
			"stun_linked":          stunLinked,
		}
		if stunInfo != nil {
			resp["stun"] = stunInfo
		}
		writeJSON(w, 200, resp)
		return
	}

	// PUT /api/mam/inbounds/{id} (update / toggle)
	if sub != "" && r.Method == http.MethodPut {
		var body InboundItem
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		if err := validateInboundSafeFields(body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		st := loadInboundsState()
		idx := -1
		for i := range st.Items {
			if st.Items[i].ID == sub {
				idx = i
				break
			}
		}
		if idx < 0 {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "入站不存在"})
			return
		}
		old := st.Items[idx]
		if body.Name != "" {
			old.Name = strings.TrimSpace(body.Name)
		}
		if body.Listen != "" {
			old.Listen = body.Listen
		}
		if body.Port >= 1 && body.Port <= 65535 {
			if err := validateInboundPortConflict(st, sub, body.Port); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			old.Port = body.Port
		} else if body.Enabled && !old.Enabled && old.Port >= 1 && old.Port <= 65535 {
			if err := validateInboundPortConflict(st, sub, old.Port); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		if body.Cipher != "" {
			old.Cipher = body.Cipher
		}
		if body.Username != "" {
			old.Username = body.Username
		}
		if body.Secret != "" && !strings.Contains(body.Secret, "••") {
			old.Secret = body.Secret
		}
		if body.SNI != "" {
			old.SNI = body.SNI
		}
		if old.Protocol == "vless-ws" {
			if strings.TrimSpace(body.WSPath) != "" {
				p := strings.TrimSpace(body.WSPath)
				if !strings.HasPrefix(p, "/") {
					p = "/" + p
				}
				old.WSPath = p
			}
			old.TLS = body.TLS
			if old.TLS && (old.CertPath == "" || old.KeyPath == "") {
				if c, k, err := ensureSelfSignedCert(old.ID, old.SNI); err == nil {
					old.CertPath, old.KeyPath = c, k
				}
			}
		}
		if old.Protocol == "vless-reality" {
			if strings.TrimSpace(old.SNI) == "" {
				old.SNI = "www.apple.com"
			}
			if strings.TrimSpace(body.Dest) != "" {
				hHost, hPort := parseRealityHandshake(old.SNI, body.Dest)
				old.Dest = fmt.Sprintf("%s:%d", hHost, hPort)
			} else if strings.TrimSpace(body.SNI) != "" || old.Dest == "" {
				old.Dest = old.SNI + ":443"
			}
			if strings.TrimSpace(body.ShortID) != "" {
				old.ShortID = strings.ToLower(strings.TrimSpace(body.ShortID))
			}
			if strings.TrimSpace(body.Flow) != "" {
				old.Flow = strings.TrimSpace(body.Flow)
			} else if old.Flow == "" {
				old.Flow = "xtls-rprx-vision"
			}
			if old.PrivateKey == "" || old.PublicKey == "" {
				if priv, pub, err := generateRealityKeyPair(); err == nil {
					old.PrivateKey, old.PublicKey = priv, pub
				}
			}
			if old.ShortID == "" {
				old.ShortID = generateRealityShortID()
			}
		}
		if old.Protocol == "anytls" && (old.CertPath == "" || old.KeyPath == "") {
			if c, k, err := ensureSelfSignedCert(old.ID, old.SNI); err == nil {
				old.CertPath, old.KeyPath = c, k
			}
		}
		if inboundSupportsMux(old.Protocol) {
			old.MuxEnabled = body.MuxEnabled
			old.BrutalEnabled = body.BrutalEnabled
			if old.BrutalEnabled {
				old.MuxEnabled = true
				if body.Enabled {
					if ok, detail := detectKernelTCPBrutal(); !ok {
						writeJSON(w, 400, map[string]any{"ok": false, "error": "无法启用 TCP Brutal：" + detail + "。请先在宿主机安装并加载 tcp-brutal 内核模块"})
						return
					}
				}
				old.BrutalUpMbps, old.BrutalDownMbps = normalizeBrutalRates(body.BrutalUpMbps, body.BrutalDownMbps)
			} else {
				old.BrutalUpMbps = 0
				old.BrutalDownMbps = 0
			}
			if old.Protocol == "vless-reality" && old.MuxEnabled {
				old.Flow = ""
			}
		} else {
			old.MuxEnabled = false
			old.BrutalEnabled = false
			old.BrutalUpMbps = 0
			old.BrutalDownMbps = 0
		}
		old.Enabled = body.Enabled
		st.Items[idx] = old
		if err := applyInboundsAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}

	// DELETE /api/mam/inbounds/{id}
	if sub != "" && r.Method == http.MethodDelete {
		st := loadInboundsState()
		next := make([]InboundItem, 0, len(st.Items))
		var removedItem *InboundItem
		for i := range st.Items {
			if st.Items[i].ID == sub {
				cp := st.Items[i]
				removedItem = &cp
				continue
			}
			next = append(next, st.Items[i])
		}
		if removedItem == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "入站不存在"})
			return
		}
		st.Items = next
		if err := applyInboundsAndSave(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		// Auto-disable orphan IN-NAME rules referencing the deleted inbound
		disabledRules := 0
		linked := collectInboundLinkedRules([]InboundItem{*removedItem}, loadRulesState())
		if orphanRules := linked[removedItem.ID]; len(orphanRules) > 0 {
			orphanIDs := make(map[string]bool, len(orphanRules))
			for _, lr := range orphanRules {
				orphanIDs[lr.ID] = true
			}
			rs := loadRulesState()
			changed := false
			for i := range rs.Items {
				if orphanIDs[rs.Items[i].ID] && rs.Items[i].Enabled {
					rs.Items[i].Enabled = false
					disabledRules++
					changed = true
				}
			}
			if changed {
				rulesMu.Lock()
				_ = saveRulesStateFile(rs)
				rulesMu.Unlock()
				mihomoTxnMu.Lock()
				if raw, rerr := os.ReadFile(*mihomoCfgPath); rerr == nil {
					if updated, uerr := replaceRulesSectionInConfig(string(raw), rs); uerr == nil {
						_ = applyConfigWithRollbackOpts(updated, false)
					}
				}
				mihomoTxnMu.Unlock()
			}
		}
		writeJSON(w, 200, map[string]any{"ok": true, "disabled_rules": disabledRules})
		return
	}

	writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
}

func buildHomeExportConfigs(it InboundItem, host string, port int, homeCIDR, mode string) (shareURI, clashYAML, singJSON string) {
	sni := it.SNI
	if sni == "" {
		sni = host
	}
	label := url.QueryEscape(it.Name)
	var clashProxy string
	var sbOut map[string]any

	switch it.Protocol {
	case "shadowsocks":
		cipher := it.Cipher
		if cipher == "" {
			cipher = "aes-256-gcm"
		}
		cred := base64.StdEncoding.EncodeToString([]byte(cipher + ":" + it.Secret))
		shareURI = fmt.Sprintf("ss://%s@%s:%d#%s", cred, host, port, label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: ss\n    server: %q\n    port: %d\n    cipher: %q\n    password: %q\n    udp: true", "🏠 "+it.Name, host, port, cipher, it.Secret)
		sbOut = map[string]any{
			"type": "shadowsocks", "tag": "home-gw", "server": host, "server_port": port, "method": cipher, "password": it.Secret,
		}
	case "trojan":
		shareURI = fmt.Sprintf("trojan://%s@%s:%d?sni=%s&allowInsecure=1#%s", url.QueryEscape(it.Secret), host, port, url.QueryEscape(sni), label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: trojan\n    server: %q\n    port: %d\n    password: %q\n    sni: %q\n    skip-cert-verify: true\n    udp: true", "🏠 "+it.Name, host, port, it.Secret, sni)
		sbOut = map[string]any{
			"type": "trojan", "tag": "home-gw", "server": host, "server_port": port, "password": it.Secret,
			"tls": map[string]any{"enabled": true, "server_name": sni, "insecure": true},
		}
	case "vless":
		shareURI = fmt.Sprintf("vless://%s@%s:%d?encryption=none&security=tls&sni=%s&allowInsecure=1#%s", it.Secret, host, port, url.QueryEscape(sni), label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: vless\n    server: %q\n    port: %d\n    uuid: %q\n    tls: true\n    servername: %q\n    skip-cert-verify: true\n    udp: true", "🏠 "+it.Name, host, port, it.Secret, sni)
		sbOut = map[string]any{
			"type": "vless", "tag": "home-gw", "server": host, "server_port": port, "uuid": it.Secret,
			"tls": map[string]any{"enabled": true, "server_name": sni, "insecure": true},
		}
	case "vless-ws":
		wsPath := it.WSPath
		if wsPath == "" {
			wsPath = "/ws"
		}
		useTLS := it.TLS || port == 443
		sec := "none"
		tlsLine := "    tls: false\n"
		if useTLS {
			sec = "tls"
			tlsLine = fmt.Sprintf("    tls: true\n    servername: %q\n    skip-cert-verify: true\n", sni)
		}
		shareURI = fmt.Sprintf("vless://%s@%s:%d?encryption=none&security=%s&type=ws&path=%s&host=%s%s#%s",
			it.Secret, host, port, sec, url.QueryEscape(wsPath), url.QueryEscape(sni),
			func() string {
				if useTLS {
					return "&sni=" + url.QueryEscape(sni) + "&allowInsecure=1"
				}
				return ""
			}(), label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: vless\n    server: %q\n    port: %d\n    uuid: %q\n%s    network: ws\n    ws-opts:\n      path: %q\n      headers:\n        Host: %q\n    udp: true", "🏠 "+it.Name, host, port, it.Secret, tlsLine, wsPath, sni)
		sbOut = map[string]any{
			"type": "vless", "tag": "home-gw", "server": host, "server_port": port, "uuid": it.Secret,
			"transport": map[string]any{"type": "ws", "path": wsPath, "headers": map[string]string{"Host": sni}},
		}
		if useTLS {
			sbOut["tls"] = map[string]any{"enabled": true, "server_name": sni, "insecure": true}
		}
	case "vless-reality":
		rSNI := strings.TrimSpace(it.SNI)
		if rSNI == "" {
			rSNI = "www.apple.com"
		}
		flow := strings.TrimSpace(it.Flow)
		if it.MuxEnabled {
			flow = ""
		} else if flow == "" {
			flow = "xtls-rprx-vision"
		}
		flowParam := ""
		flowLine := ""
		if flow != "" {
			flowParam = "&flow=" + url.QueryEscape(flow)
			flowLine = fmt.Sprintf("    flow: %q\n", flow)
		}
		shareURI = fmt.Sprintf("vless://%s@%s:%d?encryption=none%s&security=reality&sni=%s&fp=chrome&pbk=%s&sid=%s&type=tcp#%s",
			it.Secret, host, port, flowParam, url.QueryEscape(rSNI), url.QueryEscape(it.PublicKey), url.QueryEscape(it.ShortID), label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: vless\n    server: %q\n    port: %d\n    uuid: %q\n    network: tcp\n    tls: true\n    udp: true\n%s    servername: %q\n    client-fingerprint: chrome\n    reality-opts:\n      public-key: %q\n      short-id: %q", "🏠 "+it.Name, host, port, it.Secret, flowLine, rSNI, it.PublicKey, it.ShortID)
		sbOut = map[string]any{
			"type":        "vless",
			"tag":         "home-gw",
			"server":      host,
			"server_port": port,
			"uuid":        it.Secret,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": rSNI,
				"utls":        map[string]any{"enabled": true, "fingerprint": "chrome"},
				"reality": map[string]any{
					"enabled":    true,
					"public_key": it.PublicKey,
					"short_id":   it.ShortID,
				},
			},
		}
		if flow != "" {
			sbOut["flow"] = flow
		}
	case "anytls":
		shareURI = fmt.Sprintf("anytls://%s@%s:%d/?sni=%s&insecure=1#%s", url.QueryEscape(it.Secret), host, port, url.QueryEscape(sni), label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: anytls\n    server: %q\n    port: %d\n    password: %q\n    sni: %q\n    skip-cert-verify: true\n    udp: true", "🏠 "+it.Name, host, port, it.Secret, sni)
		sbOut = map[string]any{
			"type": "anytls", "tag": "home-gw", "server": host, "server_port": port, "password": it.Secret,
			"tls": map[string]any{"enabled": true, "server_name": sni, "insecure": true},
		}
	default: // mixed
		authPart := ""
		if it.Username != "" {
			authPart = url.QueryEscape(it.Username) + ":" + url.QueryEscape(it.Secret) + "@"
		}
		shareURI = fmt.Sprintf("socks5://%s%s:%d#%s", authPart, host, port, label)
		clashProxy = fmt.Sprintf("  - name: %q\n    type: socks5\n    server: %q\n    port: %d\n    username: %q\n    password: %q\n    udp: true", "🏠 "+it.Name, host, port, it.Username, it.Secret)
		sbOut = map[string]any{
			"type": "socks", "tag": "home-gw", "server": host, "server_port": port, "username": it.Username, "password": it.Secret,
		}
	}

	if it.MuxEnabled && inboundSupportsMux(it.Protocol) {
		clashProxy += "\n    smux:\n      enabled: true\n      protocol: h2mux\n      padding: true"
		sbMux := map[string]any{"enabled": true, "protocol": "h2mux", "padding": true}
		if it.BrutalEnabled {
			up, down := normalizeBrutalRates(it.BrutalUpMbps, it.BrutalDownMbps)
			clashProxy += fmt.Sprintf("\n      brutal-opts:\n        enabled: true\n        up: %d\n        down: %d", up, down)
			sbMux["brutal"] = map[string]any{"enabled": true, "up_mbps": up, "down_mbps": down}
		}
		sbOut["multiplex"] = sbMux
	}

	finalRule := "DIRECT"
	if mode == "home_proxy" {
		finalRule = fmt.Sprintf("🏠 %s", it.Name)
	}
	clashYAML = fmt.Sprintf("# m@m 回家客户端配置（模式：%s）\nproxies:\n%s\n\nrules:\n  - %q\n  - %q\n", mode, clashProxy,
		fmt.Sprintf("IP-CIDR,%s,🏠 %s,no-resolve", homeCIDR, it.Name), "MATCH,"+finalRule)

	sbFinal := "direct"
	if mode == "home_proxy" {
		sbFinal = "home-gw"
	}
	sbDoc := map[string]any{
		"outbounds": []any{sbOut, map[string]any{"type": "direct", "tag": "direct"}},
		"route": map[string]any{
			"rules": []map[string]any{{"ip_cidr": []string{homeCIDR}, "outbound": "home-gw"}},
			"final": sbFinal,
		},
	}
	sbB, _ := json.MarshalIndent(sbDoc, "", "  ")
	singJSON = string(sbB)
	return
}

func buildV2RayNGRoutingRuleset(homeCIDR, mode string) (compactJSON, prettyJSON string) {
	cidr := strings.TrimSpace(homeCIDR)
	if cidr == "" {
		cidr = "192.168.0.0/24"
	}
	var rules []map[string]any
	if mode == "home_proxy" {
		rules = []map[string]any{
			{"remarks": "m@m 家里内网走回家", "outboundTag": "proxy", "ip": []string{cidr}, "enabled": true},
			{"remarks": "其余私有网段直连", "outboundTag": "direct", "ip": []string{"geoip:private"}, "enabled": true},
			{"remarks": "国内域名直连", "outboundTag": "direct", "domain": []string{"geosite:cn"}, "enabled": true},
			{"remarks": "海外域名走家里网关", "outboundTag": "proxy", "domain": []string{"geosite:geolocation-!cn"}, "enabled": true},
			{"remarks": "国内 IP 直连", "outboundTag": "direct", "ip": []string{"geoip:cn"}, "enabled": true},
			{"remarks": "其余海外兜底走家里网关", "outboundTag": "proxy", "port": "0-65535", "enabled": true},
		}
	} else {
		rules = []map[string]any{
			{"remarks": "m@m 家里内网走回家", "outboundTag": "proxy", "ip": []string{cidr}, "enabled": true},
			{"remarks": "其余全部直连", "outboundTag": "direct", "port": "0-65535", "enabled": true},
		}
	}
	cB, _ := json.Marshal(rules)
	pB, _ := json.MarshalIndent(rules, "", "  ")
	return string(cB), string(pB)
}

type InboundConnRecord struct {
	ID          string `json:"id"`
	InboundID   string `json:"inbound_id"`
	InboundName string `json:"inbound_name"`
	InboundPort string `json:"inbound_port"`
	InboundType string `json:"inbound_type"`
	InboundUser string `json:"inbound_user,omitempty"`
	SourceIP    string `json:"source_ip"`
	SourcePort  string `json:"source_port"`
	Target      string `json:"target"`
	Network     string `json:"network"`
	Outbound    string `json:"outbound"`
	Rule        string `json:"rule,omitempty"`
	Upload      int64  `json:"upload"`
	Download    int64  `json:"download"`
	Start       string `json:"start"`
	LastSeen    int64  `json:"last_seen"`
	Active      bool   `json:"active"`
}

type inboundSummaryStat struct {
	ActiveCount int   `json:"active_count"`
	RecentCount int   `json:"recent_count"`
	Upload      int64 `json:"upload"`
	Download    int64 `json:"download"`
}

var (
	inbActMu      sync.Mutex
	inbActHistory = map[string]InboundConnRecord{}
)

func startInboundActivitySampler() {
	go func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for range ticker.C {
			_ = collectInboundActivitySnapshot()
		}
	}()
}

func resolveInboundDisplayName(inbName, inbPort, inbType string, customByID map[string]InboundItem, customByPort map[string]InboundItem) (id, display string) {
	if it, ok := customByID[inbName]; ok {
		return it.ID, it.Name
	}
	if it, ok := customByPort[inbPort]; ok {
		return it.ID, it.Name
	}
	if inbPort == "7890" || strings.Contains(strings.ToLower(inbName), "mixed") {
		return "native-mixed", "Mixed 混合代理"
	}
	if inbName != "" {
		return inbName, inbName
	}
	if inbType != "" {
		return strings.ToLower(inbType), inbType
	}
	return "inbound", "未知入站"
}

func parseMihomoInboundConns(raw []byte, st InboundsState, nowUnix int64) []InboundConnRecord {
	var payload struct {
		Connections []struct {
			ID       string   `json:"id"`
			Upload   int64    `json:"upload"`
			Download int64    `json:"download"`
			Start    string   `json:"start"`
			Chains   []string `json:"chains"`
			Rule     string   `json:"rule"`
			RulePay  string   `json:"rulePayload"`
			Metadata struct {
				Network         string `json:"network"`
				Type            string `json:"type"`
				SourceIP        string `json:"sourceIP"`
				SourcePort      string `json:"sourcePort"`
				DestinationIP   string `json:"destinationIP"`
				DestinationPort string `json:"destinationPort"`
				Host            string `json:"host"`
				InboundPort     string `json:"inboundPort"`
				InboundName     string `json:"inboundName"`
				InboundUser     string `json:"inboundUser"`
			} `json:"metadata"`
		} `json:"connections"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil
	}

	customByID := map[string]InboundItem{}
	customByPort := map[string]InboundItem{}
	for _, it := range st.Items {
		k := sanitizeKey(it.ID)
		if k != "" {
			customByID[k] = it
			customByID["home-"+k] = it
		}
		customByID[it.ID] = it
		customByID["home-"+it.ID] = it
		if it.Port > 0 {
			customByPort[strconv.Itoa(it.Port)] = it
		}
	}

	out := make([]InboundConnRecord, 0, 16)
	for _, c := range payload.Connections {
		tLower := strings.ToLower(strings.TrimSpace(c.Metadata.Type))
		nUpper := strings.ToUpper(strings.TrimSpace(c.Metadata.InboundName))
		// Skip transparent gateway TUN and native mixed(:7890) background traffic; focus on custom home inbounds
		if tLower == "tun" || nUpper == "DEFAULT-TUN" || tLower == "redir" || tLower == "tproxy" {
			continue
		}
		if _, okID := customByID[c.Metadata.InboundName]; !okID {
			if _, okPort := customByPort[c.Metadata.InboundPort]; !okPort {
				continue
			}
		}
		inbID, inbDisplay := resolveInboundDisplayName(c.Metadata.InboundName, c.Metadata.InboundPort, c.Metadata.Type, customByID, customByPort)
		targetHost := strings.TrimSpace(c.Metadata.Host)
		if targetHost == "" {
			targetHost = strings.TrimSpace(c.Metadata.DestinationIP)
		}
		target := targetHost
		if c.Metadata.DestinationPort != "" {
			if strings.Contains(targetHost, ":") {
				target = "[" + targetHost + "]:" + c.Metadata.DestinationPort
			} else {
				target = targetHost + ":" + c.Metadata.DestinationPort
			}
		}
		outbound := ""
		if len(c.Chains) > 0 {
			outbound = c.Chains[0]
		}
		ruleStr := c.Rule
		if c.RulePay != "" {
			ruleStr = c.Rule + "(" + c.RulePay + ")"
		}
		out = append(out, InboundConnRecord{
			ID:          c.ID,
			InboundID:   inbID,
			InboundName: inbDisplay,
			InboundPort: c.Metadata.InboundPort,
			InboundType: c.Metadata.Type,
			InboundUser: c.Metadata.InboundUser,
			SourceIP:    c.Metadata.SourceIP,
			SourcePort:  c.Metadata.SourcePort,
			Target:      target,
			Network:     strings.ToUpper(c.Metadata.Network),
			Outbound:    outbound,
			Rule:        ruleStr,
			Upload:      c.Upload,
			Download:    c.Download,
			Start:       c.Start,
			LastSeen:    nowUnix,
			Active:      true,
		})
	}
	return out
}

func collectInboundActivitySnapshot() map[string]any {
	st := loadInboundsState()
	nowUnix := time.Now().Unix()
	var active []InboundConnRecord
	if raw, code, err := mihomoReq("GET", "/connections", nil); err == nil && code == 200 {
		active = parseMihomoInboundConns(raw, st, nowUnix)
	}

	inbActMu.Lock()
	activeSet := make(map[string]bool, len(active))
	for _, rec := range active {
		activeSet[rec.ID] = true
		inbActHistory[rec.ID] = rec
	}
	for id, rec := range inbActHistory {
		if !activeSet[id] {
			rec.Active = false
			inbActHistory[id] = rec
		}
	}
	all := make([]InboundConnRecord, 0, len(inbActHistory))
	for _, rec := range inbActHistory {
		all = append(all, rec)
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Active != all[j].Active {
			return all[i].Active
		}
		if all[i].LastSeen != all[j].LastSeen {
			return all[i].LastSeen > all[j].LastSeen
		}
		return all[i].Start > all[j].Start
	})
	const maxHistory = 80
	if len(all) > maxHistory {
		for _, drop := range all[maxHistory:] {
			delete(inbActHistory, drop.ID)
		}
		all = all[:maxHistory]
	}
	inbActMu.Unlock()

	byInbound := map[string]*inboundSummaryStat{}
	uniqIPs := map[string]bool{}
	for _, rec := range all {
		if rec.SourceIP != "" {
			uniqIPs[rec.SourceIP] = true
		}
		bs, ok := byInbound[rec.InboundID]
		if !ok {
			bs = &inboundSummaryStat{}
			byInbound[rec.InboundID] = bs
		}
		bs.RecentCount++
		bs.Upload += rec.Upload
		bs.Download += rec.Download
		if rec.Active {
			bs.ActiveCount++
		}
	}

	// Build 1-row-per-configured-inbound channel summary (clean & concise)
	channels := buildInboundChannelSummaries(st, all)
	if active == nil {
		active = []InboundConnRecord{}
	}
	return map[string]any{
		"ok":             true,
		"active_count":   len(active),
		"recent_count":   len(all),
		"unique_clients": len(uniqIPs),
		"channels":       channels,
		"active":         active,
		"recent":         all,
		"by_inbound":     byInbound,
		"updated_at":     nowUnix,
	}
}

type InboundChannelSummary struct {
	InboundID     string `json:"inbound_id"`
	InboundName   string `json:"inbound_name"`
	Protocol      string `json:"protocol"`
	Port          int    `json:"port"`
	Enabled       bool   `json:"enabled"`
	Active        bool   `json:"active"`
	ActiveCount   int    `json:"active_count"`
	RecentCount   int    `json:"recent_count"`
	LastSourceIP  string `json:"last_source_ip"`
	LastSourceISP string `json:"last_source_isp"`
	OutboundMode  string `json:"outbound_mode"`
	OutboundHint  string `json:"outbound_hint"`
	Upload        int64  `json:"upload"`
	Download      int64  `json:"download"`
	LastSeen      int64  `json:"last_seen"`
}

type ipISPCacheEntry struct {
	label string
	at    time.Time
}

var (
	ipISPMu       sync.Mutex
	ipISPCache    = map[string]ipISPCacheEntry{}
	ipISPInFlight = map[string]bool{}
)

func formatChineseISPName(isp, org string) string {
	s := strings.ToLower(strings.TrimSpace(isp + " " + org))
	switch {
	case strings.Contains(s, "chinanet") || strings.Contains(s, "china telecom") || strings.Contains(s, "chinatelecom") || strings.Contains(s, "电信"):
		return "电信"
	case strings.Contains(s, "unicom") || strings.Contains(s, "china169") || strings.Contains(s, "联通"):
		return "联通"
	case strings.Contains(s, "china mobile") || strings.Contains(s, "cmnet") || strings.Contains(s, "cmcc") || strings.Contains(s, "移动"):
		return "移动"
	case strings.Contains(s, "broadcasting") || strings.Contains(s, "cbn") || strings.Contains(s, "广电"):
		return "广电"
	case strings.Contains(s, "cernet") || strings.Contains(s, "教育网"):
		return "教育网"
	}
	if strings.TrimSpace(isp) != "" {
		return strings.TrimSpace(isp)
	}
	return strings.TrimSpace(org)
}

func lookupIPISPCached(rawIP string) string {
	ipStr := strings.TrimSpace(rawIP)
	if ipStr == "" {
		return ""
	}
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return ""
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() {
		return "局域网"
	}
	ipISPMu.Lock()
	if ent, ok := ipISPCache[ipStr]; ok && time.Since(ent.at) < 24*time.Hour {
		ipISPMu.Unlock()
		return ent.label
	}
	if !ipISPInFlight[ipStr] {
		ipISPInFlight[ipStr] = true
		go func(target string) {
			defer func() {
				ipISPMu.Lock()
				delete(ipISPInFlight, target)
				ipISPMu.Unlock()
			}()
			cli := &http.Client{Timeout: 3 * time.Second}
			resp, err := cli.Get("http://ip-api.com/json/" + url.PathEscape(target) + "?lang=zh-CN&fields=status,country,regionName,city,isp,org")
			label := ""
			if err == nil {
				defer resp.Body.Close()
				var d struct {
					Status     string `json:"status"`
					Country    string `json:"country"`
					RegionName string `json:"regionName"`
					City       string `json:"city"`
					ISP        string `json:"isp"`
					Org        string `json:"org"`
				}
				if json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&d) == nil && d.Status == "success" {
					isp := formatChineseISPName(d.ISP, d.Org)
					loc := strings.TrimSpace(d.City)
					if loc == "" {
						loc = strings.TrimSpace(d.RegionName)
					}
					if d.Country != "" && d.Country != "中国" {
						if loc != "" {
							loc = d.Country + " " + loc
						} else {
							loc = d.Country
						}
					}
					if loc != "" && isp != "" {
						label = loc + " " + isp
					} else if loc != "" {
						label = loc
					} else {
						label = isp
					}
				}
			}
			ipISPMu.Lock()
			ipISPCache[target] = ipISPCacheEntry{label: label, at: time.Now()}
			ipISPMu.Unlock()
		}(ipStr)
	}
	ipISPMu.Unlock()
	return ""
}

func isPrivateTargetAddr(target string) bool {
	host := strings.TrimSpace(target)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast()
	}
	return false
}

func buildInboundChannelSummaries(st InboundsState, all []InboundConnRecord) []InboundChannelSummary {
	out := make([]InboundChannelSummary, 0, len(st.Items))
	for _, it := range st.Items {
		sum := InboundChannelSummary{
			InboundID:    it.ID,
			InboundName:  it.Name,
			Protocol:     it.Protocol,
			Port:         it.Port,
			Enabled:      it.Enabled,
			OutboundMode: "-",
		}
		var hasLAN, hasDirect, hasProxy bool
		var topProxyOut string
		for _, rec := range all {
			if rec.InboundID != it.ID && rec.InboundPort != strconv.Itoa(it.Port) {
				continue
			}
			sum.RecentCount++
			sum.Upload += rec.Upload
			sum.Download += rec.Download
			if rec.Active {
				sum.Active = true
				sum.ActiveCount++
			}
			if rec.LastSeen > sum.LastSeen || sum.LastSourceIP == "" {
				sum.LastSeen = rec.LastSeen
				if rec.SourceIP != "" {
					sum.LastSourceIP = rec.SourceIP
				}
			}
			outU := strings.ToUpper(strings.TrimSpace(rec.Outbound))
			if isPrivateTargetAddr(rec.Target) {
				hasLAN = true
			} else if outU == "DIRECT" {
				hasDirect = true
			} else if outU != "" && outU != "REJECT" && outU != "REJECT-DROP" {
				hasProxy = true
				if topProxyOut == "" {
					topProxyOut = rec.Outbound
				}
			}
		}
		if sum.LastSourceIP != "" {
			sum.LastSourceISP = lookupIPISPCached(sum.LastSourceIP)
		}
		switch {
		case hasLAN && hasProxy:
			sum.OutboundMode = "内网 + 代理"
			sum.OutboundHint = topProxyOut
		case hasProxy:
			sum.OutboundMode = "代理出网"
			sum.OutboundHint = topProxyOut
		case hasLAN:
			sum.OutboundMode = "内网回家"
			sum.OutboundHint = "局域网直达"
		case hasDirect:
			sum.OutboundMode = "国内直连"
			sum.OutboundHint = "DIRECT"
		}
		out = append(out, sum)
	}
	return out
}

func closeActiveInboundConnsByChannel(inboundID string) (closed, failed int) {
	st := loadInboundsState()
	raw, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return 0, 0
	}
	active := parseMihomoInboundConns(raw, st, time.Now().Unix())
	for _, rec := range active {
		if rec.ID == "" {
			continue
		}
		if inboundID != "" && rec.InboundID != inboundID {
			continue
		}
		if _, c, e := mihomoReq("DELETE", "/connections/"+url.PathEscape(rec.ID), nil); e == nil && c >= 200 && c < 300 {
			closed++
		} else {
			failed++
		}
	}
	return closed, failed
}

func closeAllActiveInboundConns() (closed, failed int) {
	st := loadInboundsState()
	raw, code, err := mihomoReq("GET", "/connections", nil)
	if err != nil || code != 200 {
		return 0, 0
	}
	active := parseMihomoInboundConns(raw, st, time.Now().Unix())
	for _, rec := range active {
		if rec.ID == "" {
			continue
		}
		if _, c, e := mihomoReq("DELETE", "/connections/"+url.PathEscape(rec.ID), nil); e == nil && c >= 200 && c < 300 {
			closed++
		} else {
			failed++
		}
	}
	return closed, failed
}
