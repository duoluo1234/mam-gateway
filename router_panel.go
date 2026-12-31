package main

// 接口与路由板块（单面板架构第一期）：mm 面板为唯一管理界面，LuCI 退役。
// 后端经 UCI（network/dhcp/firewall）+ ubus/netifd/fw4 下发；
// 非 OpenWrt 环境只读降级（看状态、禁编辑）。所有写操作：校验 → 备份 → 写 UCI →
// reload，reload 失败自动恢复备份并再次 reload。鉴权由 authMiddleware 统一覆盖
// /api/mam/*（登录 + CSRF），本文件不另设入口。

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// 可注入的运行环境（测试替换）。
var (
	routerConfigDir   = "/etc/config"
	routerBackupDir   = "/etc/mam/router-backups"
	routerReleaseFile = "/etc/openwrt_release"
	routerNetClassDir = "/sys/class/net"
	routerLookPath    = exec.LookPath
	routerRun         = func(name string, args ...string) (string, error) {
		out, err := exec.Command(name, args...).CombinedOutput()
		return strings.TrimSpace(string(out)), err
	}
	routerMu sync.Mutex
)

func routerIsOpenWrt() bool {
	if _, err := os.Stat(routerReleaseFile); err != nil {
		return false
	}
	if _, err := routerLookPath("uci"); err != nil {
		return false
	}
	return true
}

// ---------- UCI 解析/序列化（保留未知 section/option） ----------

type uciSection struct {
	Type    string
	Name    string // 可为空（匿名 section）
	Options map[string][]string
	Order   []string // option 出现顺序
}

type uciFile struct {
	Sections []*uciSection
}

var uciTokenRe = regexp.MustCompile(`'([^']*)'|"([^"]*)"|(\S+)`)

func uciTokens(line string) []string {
	var out []string
	for _, m := range uciTokenRe.FindAllStringSubmatch(line, -1) {
		switch {
		case m[1] != "":
			out = append(out, m[1])
		case m[2] != "":
			out = append(out, m[2])
		default:
			out = append(out, m[3])
		}
	}
	return out
}

func parseUCI(data string) *uciFile {
	f := &uciFile{}
	var cur *uciSection
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		toks := uciTokens(line)
		if len(toks) < 2 {
			continue
		}
		switch toks[0] {
		case "config":
			cur = &uciSection{Type: toks[1], Options: map[string][]string{}}
			if len(toks) > 2 {
				cur.Name = toks[2]
			}
			f.Sections = append(f.Sections, cur)
		case "option", "list":
			if cur == nil || len(toks) < 3 {
				continue
			}
			key := toks[1]
			if _, ok := cur.Options[key]; !ok {
				cur.Order = append(cur.Order, key)
			}
			if toks[0] == "option" {
				cur.Options[key] = []string{toks[2]}
			} else {
				cur.Options[key] = append(cur.Options[key], toks[2])
			}
		}
	}
	return f
}

func uciQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "'\\''") + "'"
}

func (f *uciFile) String() string {
	var b strings.Builder
	for _, s := range f.Sections {
		b.WriteString("\nconfig " + s.Type)
		if s.Name != "" {
			b.WriteString(" " + uciQuote(s.Name))
		}
		b.WriteString("\n")
		for _, k := range s.Order {
			vals := s.Options[k]
			if len(vals) == 1 {
				b.WriteString("\toption " + k + " " + uciQuote(vals[0]) + "\n")
			} else {
				for _, v := range vals {
					b.WriteString("\tlist " + k + " " + uciQuote(v) + "\n")
				}
			}
		}
	}
	return b.String()
}

func (s *uciSection) get(key string) string {
	if v := s.Options[key]; len(v) > 0 {
		return v[0]
	}
	return ""
}

func (s *uciSection) set(key, val string) {
	if val == "" {
		s.del(key)
		return
	}
	if _, ok := s.Options[key]; !ok {
		s.Order = append(s.Order, key)
	}
	s.Options[key] = []string{val}
}

func (s *uciSection) del(key string) {
	delete(s.Options, key)
	for i, k := range s.Order {
		if k == key {
			s.Order = append(s.Order[:i], s.Order[i+1:]...)
			break
		}
	}
}

func (f *uciFile) find(typ, name string) *uciSection {
	for _, s := range f.Sections {
		if s.Type == typ && s.Name == name {
			return s
		}
	}
	return nil
}

func loadUCI(name string) (*uciFile, error) {
	b, err := os.ReadFile(filepath.Join(routerConfigDir, name))
	if err != nil {
		if os.IsNotExist(err) {
			return &uciFile{}, nil
		}
		return nil, err
	}
	return parseUCI(string(b)), nil
}

// ---------- 校验 ----------

var routerNameRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,31}$`)

func validIPv4(s string) bool {
	ip := net.ParseIP(s)
	return ip != nil && ip.To4() != nil
}

func validPort(s string) bool {
	n, err := strconv.Atoi(s)
	return err == nil && n >= 1 && n <= 65535
}

type wanEditReq struct {
	Name     string `json:"name"`
	Device   string `json:"device"` // 物理网口（如 eth1）；空 = 保留原值，新建时自动挑空闲网口
	Proto    string `json:"proto"`  // pppoe | dhcp | static
	Username string `json:"username"`
	Password string `json:"password"` // 空 = 保持原密码
	IPAddr   string `json:"ipaddr"`
	Netmask  string `json:"netmask"`
	Gateway  string `json:"gateway"`
	DNS      string `json:"dns"`
	Metric   int    `json:"metric"`
	Role     string `json:"role"` // load | backup | pinned
	Disabled bool   `json:"disabled"`
}

func validateWANEdit(r wanEditReq) error {
	if !routerNameRe.MatchString(r.Name) || r.Name == "lan" || r.Name == "loopback" {
		return fmt.Errorf("线路名称不合法（字母/数字/下划线，且不能叫 lan）")
	}
	switch r.Proto {
	case "pppoe":
		if strings.TrimSpace(r.Username) == "" {
			return fmt.Errorf("PPPoE 必须填宽带账号")
		}
	case "dhcp":
	case "static":
		if !validIPv4(r.IPAddr) || !validIPv4(r.Netmask) || !validIPv4(r.Gateway) {
			return fmt.Errorf("静态 IP 必须填合法的 IP 地址、子网掩码和网关")
		}
	default:
		return fmt.Errorf("接入方式只能是 PPPoE / DHCP / 静态 IP")
	}
	if r.DNS != "" && !validIPv4(r.DNS) {
		return fmt.Errorf("DNS 服务器地址不合法")
	}
	if r.Metric < 0 || r.Metric > 1000 {
		return fmt.Errorf("优先级（metric）应在 0–1000 之间，数字越小越优先")
	}
	switch r.Role {
	case "", "load", "backup", "pinned":
	default:
		return fmt.Errorf("线路角色不合法")
	}
	if r.Device != "" && !validWANDevice(r.Device) {
		return fmt.Errorf("网口名称不合法（应为 eth1 这类物理网口，不能是 utun/br-lan/lo）")
	}
	return nil
}

var wanDeviceRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,31}$`)

func validWANDevice(d string) bool {
	if !wanDeviceRe.MatchString(d) {
		return false
	}
	switch d {
	case "lo", "utun", "br-lan":
		return false
	}
	return !strings.HasPrefix(d, "br-") && !strings.HasPrefix(d, "pppoe-")
}

// availableWANDevices 列出未被 LAN 桥/其它接口占用的物理网口。
// excludeName 是正在编辑的线路（它自己占的口不算占用）。
func availableWANDevices(network *uciFile, excludeName string) []string {
	used := map[string]bool{}
	for _, s := range network.Sections {
		if s.Type == "device" {
			for _, p := range s.Options["ports"] {
				used[p] = true
			}
			continue
		}
		if s.Type != "interface" || s.Name == excludeName {
			continue
		}
		if d := s.get("device"); d != "" {
			used[d] = true
		}
	}
	entries, err := os.ReadDir(routerNetClassDir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		n := e.Name()
		if used[n] || !validWANDevice(n) {
			continue
		}
		// 只认物理以太网口命名，避免把 tun/wg/docker 等虚拟口误派给 WAN
		if strings.HasPrefix(n, "eth") || strings.HasPrefix(n, "en") {
			out = append(out, n)
		}
	}
	sort.Strings(out)
	return out
}

// ensureTUNInLANZone 把 TUN 设备 utun 固化进 fw4 的 lan zone。
// LAN 流量经 TUN 转发时 fw4 按 zone 判转发：utun 不在任何 zone 会被默认
// reject（mm 路由真机实测）。返回是否发生了修改。只加不删。
func ensureTUNInLANZone(firewall *uciFile) bool {
	for _, s := range firewall.Sections {
		if s.Type != "zone" || s.get("name") != "lan" {
			continue
		}
		for _, d := range s.Options["device"] {
			if d == "utun" {
				return false
			}
		}
		if _, ok := s.Options["device"]; !ok {
			s.Order = append(s.Order, "device")
		}
		s.Options["device"] = append(s.Options["device"], "utun")
		return true
	}
	return false
}

func tunInLANZone(firewall *uciFile) bool {
	for _, s := range firewall.Sections {
		if s.Type == "zone" && s.get("name") == "lan" {
			for _, d := range s.Options["device"] {
				if d == "utun" {
					return true
				}
			}
		}
	}
	return false
}

// rootPasswordSet 读取 /etc/shadow 判断 root 是否已设密码（只回布尔，不回哈希）。
func rootPasswordSet() bool {
	b, err := os.ReadFile("/etc/shadow")
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "root:") {
			parts := strings.Split(line, ":")
			return len(parts) > 1 && parts[1] != "" && parts[1] != "*" && parts[1] != "!"
		}
	}
	return false
}

var routerChpasswd = func(password string) error {
	// 优先 chpasswd（Debian/Ubuntu）；OpenWrt BusyBox 无 chpasswd applet，
	// 回退 passwd root 从 stdin 读两次（真机实测 BusyBox passwd 支持）。
	if path, err := exec.LookPath("chpasswd"); err == nil {
		cmd := exec.Command(path)
		cmd.Stdin = strings.NewReader("root:" + password + "\n")
		out, err := cmd.CombinedOutput()
		if err != nil {
			return fmt.Errorf("设置 root 密码失败: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	cmd := exec.Command("passwd", "root")
	cmd.Stdin = strings.NewReader(password + "\n" + password + "\n")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("设置 root 密码失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	if !rootPasswordSet() {
		return fmt.Errorf("设置 root 密码失败: passwd 执行后 /etc/shadow 仍为空口令")
	}
	return nil
}

// setRouterRootPassword 首启引导设置路由器 root（SSH）密码。
// 仅 OpenWrt 主路由镜像执行；旁路由/容器模式跳过并返回 applied=false。
func setRouterRootPassword(password string) (bool, error) {
	if !routerIsOpenWrt() {
		return false, nil
	}
	if len(password) < 8 || strings.ContainsAny(password, ":\n\r\x00") {
		return false, fmt.Errorf("root 密码至少 8 位，且不能含冒号/换行")
	}
	if err := routerChpasswd(password); err != nil {
		return false, err
	}
	return true, nil
}

// ensureRouterFirewallTUN 面板启动时自愈：镜像首启/重建/导入后 utun zone
// 丢失时自动补回并 reload firewall，不依赖人工改 UCI。非 OpenWrt 直接跳过。
func ensureRouterFirewallTUN() error {
	if !routerIsOpenWrt() {
		return nil
	}
	fw, err := loadUCI("firewall")
	if err != nil || !ensureTUNInLANZone(fw) {
		return err
	}
	_, err = applyUCIChange([]string{"firewall"}, func(files map[string]*uciFile) error {
		ensureTUNInLANZone(files["firewall"])
		return nil
	}, [][]string{{"/etc/init.d/firewall", "reload"}})
	return err
}

type lanEditReq struct {
	IPAddr      string `json:"ipaddr"`
	Netmask     string `json:"netmask"`
	DHCPEnabled bool   `json:"dhcp_enabled"`
	Start       int    `json:"start"`
	Limit       int    `json:"limit"`
	LeaseTime   string `json:"leasetime"`
}

func validateLANEdit(r lanEditReq) error {
	if !validIPv4(r.IPAddr) || !validIPv4(r.Netmask) {
		return fmt.Errorf("LAN 地址和子网掩码必须是合法 IPv4")
	}
	if r.Start < 1 || r.Start > 254 || r.Limit < 1 || r.Limit > 254 || r.Start+r.Limit > 255 {
		return fmt.Errorf("DHCP 地址池范围不合法（起始 1–254、数量 1–254、且不超出网段）")
	}
	if r.LeaseTime != "" && !regexp.MustCompile(`^[0-9]+[smhd]?$`).MatchString(r.LeaseTime) {
		return fmt.Errorf("租期格式不合法（例如 12h、1d）")
	}
	return nil
}

type forwardReq struct {
	Name     string `json:"name"`
	Src      string `json:"src"` // wan 区或具体线路名，默认 wan
	SrcDPort string `json:"src_dport"`
	DestIP   string `json:"dest_ip"`
	DestPort string `json:"dest_port"`
	Proto    string `json:"proto"` // tcp | udp | tcpudp
}

func validateForward(r forwardReq) error {
	if !routerNameRe.MatchString(r.Name) {
		return fmt.Errorf("转发名称不合法（字母/数字/下划线）")
	}
	if !validPort(r.SrcDPort) {
		return fmt.Errorf("外网端口应在 1–65535 之间")
	}
	if !validIPv4(r.DestIP) {
		return fmt.Errorf("内网设备 IP 不合法")
	}
	if r.DestPort != "" && !validPort(r.DestPort) {
		return fmt.Errorf("内网端口应在 1–65535 之间")
	}
	switch r.Proto {
	case "", "tcp", "udp", "tcpudp":
	default:
		return fmt.Errorf("协议只能是 TCP / UDP / 两者")
	}
	if r.Src != "" && !routerNameRe.MatchString(r.Src) {
		return fmt.Errorf("生效线路名称不合法")
	}
	return nil
}

// ---------- 备份 + 下发 + 回滚 ----------

// applyUCIChange 备份 files 中每个 UCI 文件，执行 mutate 写回，再依次 reload；
// 任一步失败恢复全部备份并重新 reload，返回错误。
func applyUCIChange(files []string, mutate func(map[string]*uciFile) error, reloads [][]string) (string, error) {
	routerMu.Lock()
	defer routerMu.Unlock()
	loaded := map[string]*uciFile{}
	orig := map[string][]byte{}
	for _, name := range files {
		f, err := loadUCI(name)
		if err != nil {
			return "", fmt.Errorf("读取配置 %s 失败: %w", name, err)
		}
		loaded[name] = f
		b, _ := os.ReadFile(filepath.Join(routerConfigDir, name))
		orig[name] = b
	}
	if err := mutate(loaded); err != nil {
		return "", err
	}
	// 备份
	stamp := time.Now().Format("20060102-150405")
	backupPath := filepath.Join(routerBackupDir, stamp)
	if err := os.MkdirAll(backupPath, 0o700); err != nil {
		return "", fmt.Errorf("创建备份目录失败: %w", err)
	}
	for _, name := range files {
		if err := os.WriteFile(filepath.Join(backupPath, name), orig[name], 0o600); err != nil {
			return "", fmt.Errorf("备份 %s 失败: %w", name, err)
		}
	}
	restore := func() {
		for _, name := range files {
			_ = os.WriteFile(filepath.Join(routerConfigDir, name), orig[name], 0o600)
		}
		for _, cmd := range reloads {
			_, _ = routerRun(cmd[0], cmd[1:]...)
		}
	}
	for _, name := range files {
		tmp := filepath.Join(routerConfigDir, name+".mam-tmp")
		if err := os.WriteFile(tmp, []byte(loaded[name].String()), 0o600); err != nil {
			restore()
			return backupPath, fmt.Errorf("写入 %s 失败，已回滚: %w", name, err)
		}
		if err := os.Rename(tmp, filepath.Join(routerConfigDir, name)); err != nil {
			restore()
			return backupPath, fmt.Errorf("写入 %s 失败，已回滚: %w", name, err)
		}
	}
	for _, cmd := range reloads {
		if out, err := routerRun(cmd[0], cmd[1:]...); err != nil {
			restore()
			return backupPath, fmt.Errorf("应用配置失败（%s %s: %s），已自动恢复备份", cmd[0], strings.Join(cmd[1:], " "), strings.TrimSpace(out))
		}
	}
	return backupPath, nil
}

// ---------- 状态读取 ----------

type routerIfaceStatus struct {
	Name    string   `json:"name"`
	Proto   string   `json:"proto,omitempty"`
	Device  string   `json:"device,omitempty"`
	Up      bool     `json:"up"`
	IPAddrs []string `json:"ipaddrs,omitempty"`
	Gateway string   `json:"gateway,omitempty"`
	Metric  string   `json:"metric,omitempty"`
	Role    string   `json:"role,omitempty"`
	IsWAN   bool     `json:"is_wan"`
	IsLAN   bool     `json:"is_lan"`
}

// ubus network.interface dump 解析（失败返回空，调用方回退 ip 命令）。
func ubusIfaceStatus() map[string]routerIfaceStatus {
	out := map[string]routerIfaceStatus{}
	raw, err := routerRun("ubus", "call", "network.interface", "dump")
	if err != nil || raw == "" {
		return out
	}
	var dump struct {
		Interface []struct {
			Interface string `json:"interface"`
			Up        bool   `json:"up"`
			Device    string `json:"device"`
			Proto     string `json:"proto"`
			IPv4      []struct {
				Address string `json:"address"`
			} `json:"ipv4-address"`
			Route []struct {
				Target  string `json:"target"`
				Nexthop string `json:"nexthop"`
			} `json:"route"`
		} `json:"interface"`
	}
	if json.Unmarshal([]byte(raw), &dump) != nil {
		return out
	}
	for _, it := range dump.Interface {
		st := routerIfaceStatus{Name: it.Interface, Up: it.Up, Device: it.Device, Proto: it.Proto}
		for _, a := range it.IPv4 {
			st.IPAddrs = append(st.IPAddrs, a.Address)
		}
		for _, r := range it.Route {
			if r.Target == "0.0.0.0" {
				st.Gateway = r.Nexthop
			}
		}
		out[it.Interface] = st
	}
	return out
}

func defaultRoutes() []map[string]string {
	raw, err := routerRun("ip", "route", "show", "default")
	if err != nil {
		return nil
	}
	var routes []map[string]string
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		m := map[string]string{"raw": line}
		for i := 0; i+1 < len(f); i++ {
			switch f[i] {
			case "via":
				m["gateway"] = f[i+1]
			case "dev":
				m["device"] = f[i+1]
			case "metric":
				m["metric"] = f[i+1]
			}
		}
		if len(f) > 0 {
			routes = append(routes, m)
		}
	}
	return routes
}

func routerStatus() map[string]any {
	openwrt := routerIsOpenWrt()
	resp := map[string]any{
		"ok":        true,
		"openwrt":   openwrt,
		"read_only": !openwrt,
	}
	if !openwrt {
		resp["reason"] = "当前不是 OpenWrt 环境（旁路由/容器模式），接口与路由只能查看、不能编辑。到主路由镜像上打开面板即可配置。"
		var ifaces []routerIfaceStatus
		if list, err := net.Interfaces(); err == nil {
			for _, ifc := range list {
				st := routerIfaceStatus{Name: ifc.Name, Up: ifc.Flags&net.FlagUp != 0}
				if addrs, err := ifc.Addrs(); err == nil {
					for _, a := range addrs {
						st.IPAddrs = append(st.IPAddrs, a.String())
					}
				}
				ifaces = append(ifaces, st)
			}
		}
		resp["interfaces"] = ifaces
		resp["default_routes"] = defaultRoutes()
		return resp
	}

	network, _ := loadUCI("network")
	dhcp, _ := loadUCI("dhcp")
	firewall, _ := loadUCI("firewall")
	live := ubusIfaceStatus()

	var ifaces []routerIfaceStatus
	var wans []map[string]any
	var lan map[string]any
	for _, s := range network.Sections {
		if s.Type != "interface" {
			continue
		}
		st := live[s.Name]
		st.Name = s.Name
		if st.Proto == "" {
			st.Proto = s.get("proto")
		}
		if st.Device == "" {
			st.Device = s.get("device")
		}
		st.Metric = s.get("metric")
		st.Role = s.get("mam_role")
		st.IsLAN = s.Name == "lan"
		st.IsWAN = strings.HasPrefix(s.Name, "wan")
		if len(st.IPAddrs) == 0 && s.get("ipaddr") != "" {
			st.IPAddrs = []string{s.get("ipaddr")}
		}
		if st.Gateway == "" {
			st.Gateway = s.get("gateway")
		}
		ifaces = append(ifaces, st)
		if st.IsWAN {
			wans = append(wans, map[string]any{
				"name": s.Name, "proto": s.get("proto"), "device": s.get("device"),
				"username": s.get("username"), "has_password": s.get("password") != "",
				"ipaddr": s.get("ipaddr"), "netmask": s.get("netmask"),
				"gateway": s.get("gateway"), "dns": s.get("dns"),
				"metric": s.get("metric"), "role": s.get("mam_role"),
				"disabled": s.get("disabled") == "1",
				"up":       st.Up, "live_ipaddrs": st.IPAddrs, "live_gateway": st.Gateway,
			})
		}
		if st.IsLAN {
			lan = map[string]any{"ipaddr": s.get("ipaddr"), "netmask": s.get("netmask"), "device": s.get("device")}
		}
	}
	sort.Slice(ifaces, func(i, j int) bool { return ifaces[i].Name < ifaces[j].Name })

	dhcpInfo := map[string]any{"enabled": false}
	if s := dhcp.find("dhcp", "lan"); s != nil {
		dhcpInfo = map[string]any{
			"enabled":   s.get("ignore") != "1",
			"start":     s.get("start"),
			"limit":     s.get("limit"),
			"leasetime": s.get("leasetime"),
		}
	}

	var forwards []map[string]any
	for _, s := range firewall.Sections {
		if s.Type != "redirect" {
			continue
		}
		forwards = append(forwards, map[string]any{
			"name": s.get("name"), "src": s.get("src"), "src_dport": s.get("src_dport"),
			"dest": s.get("dest"), "dest_ip": s.get("dest_ip"), "dest_port": s.get("dest_port"),
			"proto": s.get("proto"), "enabled": s.get("enabled") != "0",
		})
	}

	resp["interfaces"] = ifaces
	resp["tun_zone_ok"] = tunInLANZone(firewall)
	resp["available_devices"] = availableWANDevices(network, "")
	resp["wans"] = wans
	resp["lan"] = lan
	resp["dhcp"] = dhcpInfo
	resp["forwards"] = forwards
	resp["default_routes"] = defaultRoutes()
	resp["multiwan"] = map[string]any{
		"wan_count":      len(wans),
		"default_routes": resp["default_routes"],
		"note":           "多线状态：上方默认路由即当前出网路径；ECMP 权重/PBR 编辑在后续期，角色与优先级已可在此设置。",
	}
	return resp
}

// ---------- HTTP handlers（鉴权由 authMiddleware 覆盖） ----------

func routerWriteGuard(w http.ResponseWriter) bool {
	if !routerIsOpenWrt() {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok": false, "read_only": true,
			"error": "当前不是 OpenWrt 环境，接口与路由为只读，不能保存配置。",
		})
		return false
	}
	return true
}

func decodeRouterJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "请求格式不合法"})
		return false
	}
	return true
}

func handleRouterStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "GET only"})
		return
	}
	writeJSON(w, 200, routerStatus())
}

func handleRouterWANSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !routerWriteGuard(w) {
		return
	}
	var req wanEditReq
	if !decodeRouterJSON(w, r, &req) {
		return
	}
	if err := validateWANEdit(req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	backup, err := applyUCIChange([]string{"network", "firewall"}, func(files map[string]*uciFile) error {
		f := files["network"]
		s := f.find("interface", req.Name)
		if s == nil {
			s = &uciSection{Type: "interface", Name: req.Name, Options: map[string][]string{}}
			f.Sections = append(f.Sections, s)
		}
		// device 必须落盘：缺 device 时 netifd 不知道拨号/取址走哪个物理口，
		// 线路建了也起不来（mm 路由真机实测）。空值依次保留原值/自动挑空闲口。
		device := req.Device
		if device == "" {
			device = s.get("device")
		}
		if device == "" {
			if avail := availableWANDevices(f, req.Name); len(avail) > 0 {
				device = avail[0]
			}
		}
		if device == "" || !validWANDevice(device) {
			return fmt.Errorf("找不到空闲物理网口给线路 %s，请在「网口」里填写 eth1 这类设备名", req.Name)
		}
		s.set("device", device)
		ensureTUNInLANZone(files["firewall"])
		s.set("proto", req.Proto)
		// 清掉其它接入方式的残留字段，避免 netifd 误读
		for _, k := range []string{"username", "password", "ipaddr", "netmask", "gateway", "dns"} {
			if k != "password" || req.Password != "" || req.Proto != "pppoe" {
				s.del(k)
			}
		}
		switch req.Proto {
		case "pppoe":
			s.set("username", req.Username)
			if req.Password != "" {
				s.set("password", req.Password)
			}
			if s.get("password") == "" {
				return fmt.Errorf("PPPoE 必须填宽带密码")
			}
		case "static":
			s.set("ipaddr", req.IPAddr)
			s.set("netmask", req.Netmask)
			s.set("gateway", req.Gateway)
			s.set("dns", req.DNS)
		}
		if req.Metric > 0 {
			s.set("metric", strconv.Itoa(req.Metric))
		} else {
			s.del("metric")
		}
		s.set("mam_role", req.Role)
		if req.Disabled {
			s.set("disabled", "1")
		} else {
			s.del("disabled")
		}
		return nil
	}, [][]string{{"ubus", "call", "network", "reload"}, {"/etc/init.d/firewall", "reload"}})
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error(), "backup": backup})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "backup": backup, "message": "线路 " + req.Name + " 已保存并应用"})
}

func handleRouterLANSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !routerWriteGuard(w) {
		return
	}
	var req lanEditReq
	if !decodeRouterJSON(w, r, &req) {
		return
	}
	if err := validateLANEdit(req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	backup, err := applyUCIChange([]string{"network", "dhcp", "firewall"}, func(files map[string]*uciFile) error {
		ensureTUNInLANZone(files["firewall"])
		lan := files["network"].find("interface", "lan")
		if lan == nil {
			return fmt.Errorf("找不到 LAN 接口配置")
		}
		lan.set("ipaddr", req.IPAddr)
		lan.set("netmask", req.Netmask)
		d := files["dhcp"].find("dhcp", "lan")
		if d == nil {
			d = &uciSection{Type: "dhcp", Name: "lan", Options: map[string][]string{}}
			files["dhcp"].Sections = append(files["dhcp"].Sections, d)
			d.set("interface", "lan")
		}
		if req.DHCPEnabled {
			d.del("ignore")
		} else {
			d.set("ignore", "1")
		}
		d.set("start", strconv.Itoa(req.Start))
		d.set("limit", strconv.Itoa(req.Limit))
		d.set("leasetime", req.LeaseTime)
		// DHCP 下发的网关/DNS 必须跟随 LAN 地址：种子 dhcp_option 写死
		// 192.168.1.1，改 LAN 后客户端拿到旧 DNS（真机实测）。
		opts := []string{}
		for _, o := range d.Options["dhcp_option"] {
			if strings.HasPrefix(o, "3,") || strings.HasPrefix(o, "6,") {
				continue
			}
			opts = append(opts, o)
		}
		opts = append(opts, "3,"+req.IPAddr, "6,"+req.IPAddr)
		d.Options["dhcp_option"] = opts
		return nil
	}, [][]string{{"ubus", "call", "network", "reload"}, {"/etc/init.d/dnsmasq", "restart"}, {"/etc/init.d/firewall", "reload"}})
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error(), "backup": backup})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "backup": backup,
		"message": "LAN 与 DHCP 已保存。面板新地址：http://" + req.IPAddr + "/"})
}

func handleRouterForwardSave(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !routerWriteGuard(w) {
		return
	}
	var req forwardReq
	if !decodeRouterJSON(w, r, &req) {
		return
	}
	if err := validateForward(req); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if req.Src == "" {
		req.Src = "wan"
	}
	if req.Proto == "" {
		req.Proto = "tcpudp"
	}
	if req.DestPort == "" {
		req.DestPort = req.SrcDPort
	}
	backup, err := applyUCIChange([]string{"firewall"}, func(files map[string]*uciFile) error {
		f := files["firewall"]
		for _, s := range f.Sections {
			if s.Type == "redirect" && s.get("name") == req.Name {
				return fmt.Errorf("已有一条同名端口转发，请换个名称")
			}
			if s.Type == "redirect" && s.get("src") == req.Src && s.get("src_dport") == req.SrcDPort && s.get("proto") == req.Proto {
				return fmt.Errorf("外网端口 %s（%s）已被占用", req.SrcDPort, req.Proto)
			}
		}
		s := &uciSection{Type: "redirect", Options: map[string][]string{}}
		s.set("name", req.Name)
		s.set("src", req.Src)
		s.set("src_dport", req.SrcDPort)
		s.set("dest", "lan")
		s.set("dest_ip", req.DestIP)
		s.set("dest_port", req.DestPort)
		s.set("proto", req.Proto)
		s.set("enabled", "1")
		f.Sections = append(f.Sections, s)
		return nil
	}, [][]string{{"/etc/init.d/firewall", "reload"}})
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error(), "backup": backup})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "backup": backup, "message": "端口转发已添加并应用"})
}

func handleRouterForwardDelete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	if !routerWriteGuard(w) {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if !decodeRouterJSON(w, r, &req) {
		return
	}
	if !routerNameRe.MatchString(req.Name) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "转发名称不合法"})
		return
	}
	backup, err := applyUCIChange([]string{"firewall"}, func(files map[string]*uciFile) error {
		f := files["firewall"]
		for i, s := range f.Sections {
			if s.Type == "redirect" && s.get("name") == req.Name {
				f.Sections = append(f.Sections[:i], f.Sections[i+1:]...)
				return nil
			}
		}
		return fmt.Errorf("找不到这条端口转发")
	}, [][]string{{"/etc/init.d/firewall", "reload"}})
	if err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error(), "backup": backup})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "backup": backup, "message": "端口转发已删除"})
}
