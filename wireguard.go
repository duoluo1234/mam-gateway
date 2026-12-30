package main

import (
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var wgStatePath = flag.String("wg-state", "/etc/mihomo/wireguard-state.json", "wireguard state json path")

const wgConfPath = "/etc/wireguard/wg0.conf"

type WGPeer struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Address      string `json:"address"` // e.g. 10.66.66.2/32
	PrivateKey   string `json:"private_key,omitempty"`
	PublicKey    string `json:"public_key"`
	PresharedKey string `json:"preshared_key,omitempty"`
	Enabled      bool   `json:"enabled"`
	CreatedAt    string `json:"created_at"`
}

type WGState struct {
	Enabled    bool     `json:"enabled"`
	Interface  string   `json:"interface"`
	Port       int      `json:"port"`
	Subnet     string   `json:"subnet"` // e.g. 10.66.66.1/24
	MTU        int      `json:"mtu"`
	Endpoint   string   `json:"endpoint"`
	ExtPort    int      `json:"ext_port"`
	HomeCIDR   string   `json:"home_cidr"`
	PrivateKey string   `json:"private_key,omitempty"`
	PublicKey  string   `json:"public_key"`
	Peers      []WGPeer `json:"peers"`
}

type WGPeerRuntime struct {
	Endpoint        string `json:"endpoint"`
	LatestHandshake int64  `json:"latest_handshake"`
	Online          bool   `json:"online"`
	RxBytes         int64  `json:"rx_bytes"`
	TxBytes         int64  `json:"tx_bytes"`
}

var wgMu sync.Mutex

func genWGKeyPair() (privB64, pubB64 string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	return base64.StdEncoding.EncodeToString(priv.Bytes()),
		base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

func genWGPSK() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.StdEncoding.EncodeToString(b)
}

func defaultWGState() WGState {
	priv, pub, _ := genWGKeyPair()
	return WGState{
		Enabled:    false,
		Interface:  "wg0",
		Port:       51820,
		Subnet:     "10.66.66.1/24",
		MTU:        1420,
		Endpoint:   "",
		ExtPort:    51820,
		HomeCIDR:   "192.168.0.0/24",
		PrivateKey: priv,
		PublicKey:  pub,
		Peers:      []WGPeer{},
	}
}

func loadWGState() WGState {
	wgMu.Lock()
	defer wgMu.Unlock()
	if b, err := os.ReadFile(*wgStatePath); err == nil {
		var st WGState
		if json.Unmarshal(b, &st) == nil && st.PublicKey != "" {
			if st.Interface == "" {
				st.Interface = "wg0"
			}
			if st.Port <= 0 {
				st.Port = 51820
			}
			if st.Subnet == "" {
				st.Subnet = "10.66.66.1/24"
			}
			if st.MTU <= 0 {
				st.MTU = 1420
			}
			if st.HomeCIDR == "" {
				st.HomeCIDR = "192.168.0.0/24"
			}
			if st.Peers == nil {
				st.Peers = []WGPeer{}
			}
			return st
		}
	}
	st := defaultWGState()
	_ = saveWGStateLocked(st)
	return st
}

func saveWGStateLocked(st WGState) error {
	if err := os.MkdirAll(filepath.Dir(*wgStatePath), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(*wgStatePath, b, 0o600)
}

func parseSubnetBase(subnet string) (serverIP string, netCIDR string, prefix3 string, err error) {
	ip, ipNet, err := net.ParseCIDR(strings.TrimSpace(subnet))
	if err != nil {
		return "", "", "", fmt.Errorf("无效的隧道网段: %s", subnet)
	}
	v4 := ip.To4()
	if v4 == nil {
		return "", "", "", fmt.Errorf("当前仅支持 IPv4 隧道网段（如 10.66.66.1/24）")
	}
	return v4.String(), ipNet.String(), fmt.Sprintf("%d.%d.%d.", v4[0], v4[1], v4[2]), nil
}

func allocateNextWGPeerIP(st WGState) (string, error) {
	srvIP, _, prefix3, err := parseSubnetBase(st.Subnet)
	if err != nil {
		return "", err
	}
	used := map[string]bool{srvIP: true}
	for _, p := range st.Peers {
		ipPart := strings.Split(p.Address, "/")[0]
		used[ipPart] = true
	}
	for i := 2; i <= 254; i++ {
		cand := fmt.Sprintf("%s%d", prefix3, i)
		if !used[cand] {
			return cand + "/32", nil
		}
	}
	return "", fmt.Errorf("隧道子网 IP 已分配完")
}

func sanitizeWGLine(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.TrimSpace(s)
}

func buildWGServerConfig(st WGState, outIface string) (string, error) {
	if outIface == "" {
		outIface = "eth0"
	}
	_, netCIDR, _, err := parseSubnetBase(st.Subnet)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("# Managed by m@m Gateway\n")
	b.WriteString("[Interface]\n")
	b.WriteString(fmt.Sprintf("Address = %s\n", sanitizeWGLine(st.Subnet)))
	b.WriteString(fmt.Sprintf("ListenPort = %d\n", st.Port))
	b.WriteString(fmt.Sprintf("MTU = %d\n", st.MTU))
	b.WriteString(fmt.Sprintf("PrivateKey = %s\n", sanitizeWGLine(st.PrivateKey)))
	b.WriteString("PostUp = sysctl -w net.ipv4.ip_forward=1 >/dev/null 2>&1 || true\n")
	b.WriteString(fmt.Sprintf("PostUp = iptables -t nat -C POSTROUTING -s %s -o %s -j MASQUERADE 2>/dev/null || iptables -t nat -A POSTROUTING -s %s -o %s -j MASQUERADE\n", netCIDR, outIface, netCIDR, outIface))
	b.WriteString("PostUp = iptables -C FORWARD -i %i -j ACCEPT 2>/dev/null || iptables -A FORWARD -i %i -j ACCEPT\n")
	b.WriteString("PostUp = iptables -C FORWARD -o %i -j ACCEPT 2>/dev/null || iptables -A FORWARD -o %i -j ACCEPT\n")
	b.WriteString(fmt.Sprintf("PostDown = iptables -t nat -D POSTROUTING -s %s -o %s -j MASQUERADE 2>/dev/null || true\n", netCIDR, outIface))
	b.WriteString("PostDown = iptables -D FORWARD -i %i -j ACCEPT 2>/dev/null || true\n")
	b.WriteString("PostDown = iptables -D FORWARD -o %i -j ACCEPT 2>/dev/null || true\n")

	for _, p := range st.Peers {
		if !p.Enabled {
			continue
		}
		b.WriteString(fmt.Sprintf("\n# Peer: %s (%s)\n", sanitizeWGLine(p.Name), sanitizeWGLine(p.ID)))
		b.WriteString("[Peer]\n")
		b.WriteString(fmt.Sprintf("PublicKey = %s\n", sanitizeWGLine(p.PublicKey)))
		if p.PresharedKey != "" {
			b.WriteString(fmt.Sprintf("PresharedKey = %s\n", sanitizeWGLine(p.PresharedKey)))
		}
		b.WriteString(fmt.Sprintf("AllowedIPs = %s\n", sanitizeWGLine(p.Address)))
	}
	return b.String(), nil
}

func buildWGClientConfig(st WGState, p WGPeer, endpoint string, extPort int, homeCIDR, mode string) (string, error) {
	srvIP, netCIDR, _, err := parseSubnetBase(st.Subnet)
	if err != nil {
		return "", err
	}
	endpoint = sanitizeWGLine(endpoint)
	if endpoint == "" {
		endpoint = "your-ddns.example.com"
	}
	if extPort <= 0 || extPort > 65535 {
		extPort = st.Port
	}
	homeCIDR = sanitizeWGLine(homeCIDR)
	if homeCIDR == "" {
		homeCIDR = "192.168.0.0/24"
	}
	allowed := fmt.Sprintf("%s, %s", netCIDR, homeCIDR)
	if mode == "home_proxy" {
		// Server tunnel is IPv4-only; advertising ::/0 without IPv6 server subnet causes client IPv6 blackhole
		allowed = "0.0.0.0/0"
	}
	var b strings.Builder
	b.WriteString("[Interface]\n")
	b.WriteString(fmt.Sprintf("PrivateKey = %s\n", sanitizeWGLine(p.PrivateKey)))
	b.WriteString(fmt.Sprintf("Address = %s\n", sanitizeWGLine(p.Address)))
	b.WriteString(fmt.Sprintf("DNS = %s\n", sanitizeWGLine(srvIP)))
	b.WriteString(fmt.Sprintf("MTU = %d\n", st.MTU))
	b.WriteString("\n[Peer]\n")
	b.WriteString(fmt.Sprintf("PublicKey = %s\n", sanitizeWGLine(st.PublicKey)))
	if p.PresharedKey != "" {
		b.WriteString(fmt.Sprintf("PresharedKey = %s\n", sanitizeWGLine(p.PresharedKey)))
	}
	b.WriteString(fmt.Sprintf("Endpoint = %s:%d\n", endpoint, extPort))
	b.WriteString(fmt.Sprintf("AllowedIPs = %s\n", allowed))
	b.WriteString("PersistentKeepalive = 25\n")
	return b.String(), nil
}

func renderLocalQRSVG(text string) string {
	if _, err := exec.LookPath("qrencode"); err != nil {
		return ""
	}
	cmd := exec.Command("qrencode", "-t", "SVG", "-m", "2", "--inline", "-o", "-")
	cmd.Stdin = strings.NewReader(text)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func isWGInterfaceUp(iface string) bool {
	if iface == "" {
		iface = "wg0"
	}
	_, err := os.Stat("/sys/class/net/" + iface)
	return err == nil
}

func readWGRuntime(iface string) map[string]WGPeerRuntime {
	res := map[string]WGPeerRuntime{}
	if !isWGInterfaceUp(iface) {
		return res
	}
	out, err := exec.Command("wg", "show", iface, "dump").Output()
	if err != nil {
		return res
	}
	now := time.Now().Unix()
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	for i, line := range lines {
		if i == 0 {
			continue // interface header
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 7 {
			continue
		}
		pub := parts[0]
		ep := parts[2]
		if ep == "(none)" {
			ep = ""
		}
		hs, _ := strconv.ParseInt(parts[4], 10, 64)
		rx, _ := strconv.ParseInt(parts[5], 10, 64)
		tx, _ := strconv.ParseInt(parts[6], 10, 64)
		res[pub] = WGPeerRuntime{
			Endpoint:        ep,
			LatestHandshake: hs,
			Online:          hs > 0 && (now-hs) < 180,
			RxBytes:         rx,
			TxBytes:         tx,
		}
	}
	return res
}

func applyWGState(st WGState, hotSync bool) error {
	if _, err := exec.LookPath("wg"); err != nil {
		return fmt.Errorf("未检测到 wireguard-tools（请先安装 apt install -y wireguard-tools）")
	}
	outIface := detectPrimaryIface()
	confText, err := buildWGServerConfig(st, outIface)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(wgConfPath), 0o700); err != nil {
		return err
	}
	if err := atomicWriteFile(wgConfPath, []byte(confText), 0o600); err != nil {
		return err
	}
	iface := st.Interface
	if iface == "" {
		iface = "wg0"
	}
	if !st.Enabled {
		disOut, disErr := exec.Command("systemctl", "disable", "--now", "wg-quick@"+iface).CombinedOutput()
		if isWGInterfaceUp(iface) {
			if out, err := exec.Command("wg-quick", "down", iface).CombinedOutput(); err != nil && isWGInterfaceUp(iface) {
				return fmt.Errorf("停止 WireGuard 接口 %s 失败: %s", iface, strings.TrimSpace(string(out)))
			}
		}
		if disErr != nil && !strings.Contains(strings.ToLower(string(disOut)), "not-found") && !strings.Contains(strings.ToLower(string(disOut)), "no such file") {
			return fmt.Errorf("禁用 wg-quick@%s 自启失败: %s", iface, strings.TrimSpace(string(disOut)))
		}
		return nil
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]{1,15}$`).MatchString(iface) {
		return fmt.Errorf("非法的 WireGuard 网卡名: %q", iface)
	}
	if hotSync && isWGInterfaceUp(iface) {
		// Hot-sync peer changes without dropping existing tunnels
		out, err := exec.Command("bash", "-c", "wg syncconf "+iface+" <(wg-quick strip "+iface+")").CombinedOutput()
		if err == nil {
			return nil
		}
		// Fallback to restart if syncconf fails
		_ = out
	}
	if isWGInterfaceUp(iface) {
		_, _ = exec.Command("wg-quick", "down", iface).CombinedOutput()
	}
	if out, err := exec.Command("wg-quick", "up", iface).CombinedOutput(); err != nil {
		return fmt.Errorf("启动 WireGuard 失败: %s", strings.TrimSpace(string(out)))
	}
	if enOut, enErr := exec.Command("systemctl", "enable", "wg-quick@"+iface).CombinedOutput(); enErr != nil {
		return fmt.Errorf("WireGuard 已启动但配置开机自启失败: %s", strings.TrimSpace(string(enOut)))
	}
	return nil
}

func handleWireGuard(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/wg")
	sub = strings.TrimPrefix(sub, "/")

	// GET /api/mam/wg
	if sub == "" && r.Method == http.MethodGet {
		st := loadWGState()
		_, wgErr := exec.LookPath("wg")
		running := isWGInterfaceUp(st.Interface)
		rt := readWGRuntime(st.Interface)
		peersOut := make([]map[string]any, 0, len(st.Peers))
		for _, p := range st.Peers {
			pr := rt[p.PublicKey]
			peersOut = append(peersOut, map[string]any{
				"id":               p.ID,
				"name":             p.Name,
				"address":          p.Address,
				"public_key":       p.PublicKey,
				"enabled":          p.Enabled,
				"created_at":       p.CreatedAt,
				"online":           pr.Online,
				"latest_handshake": pr.LatestHandshake,
				"remote_endpoint":  pr.Endpoint,
				"rx_bytes":         pr.RxBytes,
				"tx_bytes":         pr.TxBytes,
			})
		}
		writeJSON(w, 200, map[string]any{
			"ok":              true,
			"tools_installed": wgErr == nil,
			"running":         running,
			"primary_iface":   detectPrimaryIface(),
			"config": map[string]any{
				"enabled":    st.Enabled,
				"interface":  st.Interface,
				"port":       st.Port,
				"subnet":     st.Subnet,
				"mtu":        st.MTU,
				"endpoint":   st.Endpoint,
				"ext_port":   st.ExtPort,
				"home_cidr":  st.HomeCIDR,
				"public_key": st.PublicKey,
			},
			"peers": peersOut,
		})
		return
	}

	// POST /api/mam/wg/config
	if sub == "config" && r.Method == http.MethodPost {
		var body struct {
			Enabled  *bool  `json:"enabled"`
			Port     int    `json:"port"`
			Subnet   string `json:"subnet"`
			MTU      int    `json:"mtu"`
			Endpoint string `json:"endpoint"`
			ExtPort  int    `json:"ext_port"`
			HomeCIDR string `json:"home_cidr"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		st := loadWGState()
		if body.Enabled != nil {
			st.Enabled = *body.Enabled
		}
		if body.Port >= 1 && body.Port <= 65535 {
			if body.Port == 53 || body.Port == 80 || body.Port == 7874 || body.Port == 7890 || body.Port == 9090 || body.Port == 9099 {
				writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("端口 %d 为系统保留端口", body.Port)})
				return
			}
			for _, inb := range loadInboundsState().Items {
				if inb.Enabled && inb.Port == body.Port {
					writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("端口 %d 已被代理入站「%s」占用", body.Port, inb.Name)})
					return
				}
			}
			st.Port = body.Port
		}
		if strings.TrimSpace(body.Subnet) != "" {
			if _, _, _, err := parseSubnetBase(body.Subnet); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
				return
			}
			st.Subnet = strings.TrimSpace(body.Subnet)
		}
		if body.MTU >= 1280 && body.MTU <= 1500 {
			st.MTU = body.MTU
		}
		st.Endpoint = strings.TrimSpace(body.Endpoint)
		if body.ExtPort >= 1 && body.ExtPort <= 65535 {
			st.ExtPort = body.ExtPort
		} else {
			st.ExtPort = st.Port
		}
		if strings.TrimSpace(body.HomeCIDR) != "" {
			st.HomeCIDR = strings.TrimSpace(body.HomeCIDR)
		}
		if err := applyWGState(st, false); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		wgMu.Lock()
		err := saveWGStateLocked(st)
		wgMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "running": isWGInterfaceUp(st.Interface)})
		return
	}

	// POST /api/mam/wg/peers (add peer)
	if sub == "peers" && r.Method == http.MethodPost {
		var body struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		name := strings.TrimSpace(body.Name)
		if name == "" {
			name = "移动设备"
		}
		st := loadWGState()
		addr, err := allocateNextWGPeerIP(st)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		priv, pub, err := genWGKeyPair()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		idB := make([]byte, 4)
		_, _ = rand.Read(idB)
		peer := WGPeer{
			ID:           "wgp-" + hex.EncodeToString(idB),
			Name:         name,
			Address:      addr,
			PrivateKey:   priv,
			PublicKey:    pub,
			PresharedKey: genWGPSK(),
			Enabled:      true,
			CreatedAt:    time.Now().Format("2006-01-02 15:04"),
		}
		st.Peers = append(st.Peers, peer)
		if st.Enabled {
			if err := applyWGState(st, true); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		wgMu.Lock()
		err = saveWGStateLocked(st)
		wgMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true, "peer": map[string]any{
			"id": peer.ID, "name": peer.Name, "address": peer.Address, "public_key": peer.PublicKey, "enabled": peer.Enabled,
		}})
		return
	}

	// POST /api/mam/wg/peers/{id}/export
	if strings.HasPrefix(sub, "peers/") && strings.HasSuffix(sub, "/export") && r.Method == http.MethodPost {
		id := strings.TrimSuffix(strings.TrimPrefix(sub, "peers/"), "/export")
		var req struct {
			Endpoint string `json:"endpoint"`
			ExtPort  int    `json:"ext_port"`
			HomeCIDR string `json:"home_cidr"`
			Mode     string `json:"mode"` // "home_only" | "home_proxy"
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		st := loadWGState()
		var target *WGPeer
		for i := range st.Peers {
			if st.Peers[i].ID == id {
				target = &st.Peers[i]
				break
			}
		}
		if target == nil {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "设备不存在"})
			return
		}
		ep := strings.TrimSpace(req.Endpoint)
		if ep == "" {
			ep = st.Endpoint
		}
		extPort := req.ExtPort
		if extPort <= 0 {
			extPort = st.ExtPort
		}
		if extPort <= 0 {
			extPort = st.Port
		}
		cidr := strings.TrimSpace(req.HomeCIDR)
		if cidr == "" {
			cidr = st.HomeCIDR
		}
		mode := req.Mode
		if mode != "home_proxy" {
			mode = "home_only"
		}
		conf, err := buildWGClientConfig(st, *target, ep, extPort, cidr, mode)
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":       true,
			"name":     target.Name,
			"filename": sanitizeKey(target.Name) + ".conf",
			"config":   conf,
			"qr_svg":   renderLocalQRSVG(conf),
		})
		return
	}

	// PUT /api/mam/wg/peers/{id} (toggle / rename)
	if strings.HasPrefix(sub, "peers/") && r.Method == http.MethodPut {
		id := strings.TrimPrefix(sub, "peers/")
		var body struct {
			Name    string `json:"name"`
			Enabled *bool  `json:"enabled"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
			return
		}
		st := loadWGState()
		idx := -1
		for i := range st.Peers {
			if st.Peers[i].ID == id {
				idx = i
				break
			}
		}
		if idx < 0 {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "设备不存在"})
			return
		}
		if strings.TrimSpace(body.Name) != "" {
			st.Peers[idx].Name = strings.TrimSpace(body.Name)
		}
		if body.Enabled != nil {
			st.Peers[idx].Enabled = *body.Enabled
		}
		if st.Enabled {
			if err := applyWGState(st, true); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		wgMu.Lock()
		err := saveWGStateLocked(st)
		wgMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}

	// DELETE /api/mam/wg/peers/{id}
	if strings.HasPrefix(sub, "peers/") && r.Method == http.MethodDelete {
		id := strings.TrimPrefix(sub, "peers/")
		st := loadWGState()
		next := make([]WGPeer, 0, len(st.Peers))
		found := false
		for _, p := range st.Peers {
			if p.ID == id {
				found = true
				continue
			}
			next = append(next, p)
		}
		if !found {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "设备不存在"})
			return
		}
		st.Peers = next
		if st.Enabled {
			if err := applyWGState(st, true); err != nil {
				writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
				return
			}
		}
		wgMu.Lock()
		err := saveWGStateLocked(st)
		wgMu.Unlock()
		if err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{"ok": true})
		return
	}

	writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
}
