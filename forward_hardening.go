package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const (
	forwardPolicyStatePath = "/etc/mam/forward-policy.json"
	forwardPolicyUnitPath  = "/etc/systemd/system/mam-forward-policy.service"
)

type ForwardPolicyState struct {
	Enabled   bool   `json:"enabled"`
	Iface     string `json:"iface,omitempty"`
	AppliedAt string `json:"applied_at,omitempty"`
	Rules     int    `json:"rules,omitempty"`
}

// forwardAllowRules is the explicit allow-list for forwarded traffic. It
// preserves the gateway's LAN routing, Mihomo TUN transparent proxying and
// WireGuard forwarding while the FORWARD default policy becomes DROP.
func forwardAllowRules(iface string) [][]string {
	return [][]string{
		{"-m", "conntrack", "--ctstate", "RELATED,ESTABLISHED", "-j", "ACCEPT"},
		{"-i", iface, "-o", iface, "-j", "ACCEPT"},
		{"-i", iface, "-o", "utun", "-j", "ACCEPT"},
		{"-i", "utun", "-o", iface, "-j", "ACCEPT"},
		{"-i", "wg0", "-j", "ACCEPT"},
		{"-o", "wg0", "-j", "ACCEPT"},
	}
}

func forwardPolicyIsDrop(bin string) bool {
	out, err := exec.Command(bin, "-S", "FORWARD").Output()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "-P" && fields[1] == "FORWARD" {
			return fields[2] == "DROP"
		}
	}
	return false
}

// applyForwardPolicy installs the allow-list before switching the policy to
// DROP, so forwarding is never interrupted without its required rules in place.
func applyForwardPolicy(iface string) ([]string, error) {
	iface = strings.TrimSpace(iface)
	if iface == "" {
		iface = detectPrimaryIface()
	}
	if iface == "" {
		return nil, fmt.Errorf("未检测到主网卡，无法应用 FORWARD 加固策略")
	}
	rules := forwardAllowRules(iface)
	var applied []string
	var errs []string
	for _, bin := range []string{"iptables", "ip6tables"} {
		path, err := exec.LookPath(bin)
		if err != nil {
			if bin == "iptables" {
				return applied, fmt.Errorf("未安装 iptables，无法应用 FORWARD 加固策略")
			}
			continue
		}
		for _, rule := range rules {
			if exec.Command(path, append([]string{"-C", "FORWARD"}, rule...)...).Run() == nil {
				continue
			}
			if out, err := exec.Command(path, append([]string{"-A", "FORWARD"}, rule...)...).CombinedOutput(); err != nil {
				errs = append(errs, fmt.Sprintf("%s -A FORWARD %s: %s", bin, strings.Join(rule, " "), strings.TrimSpace(string(out))))
				continue
			}
			applied = append(applied, bin+" -A FORWARD "+strings.Join(rule, " "))
		}
		// Older netopt versions added a broad "-o <iface> ACCEPT". The precise
		// allow-list above supersedes it; removing it keeps unknown input
		// interfaces from reaching the primary NIC.
		legacy := []string{"-o", iface, "-j", "ACCEPT"}
		if exec.Command(path, append([]string{"-C", "FORWARD"}, legacy...)...).Run() == nil {
			if out, err := exec.Command(path, append([]string{"-D", "FORWARD"}, legacy...)...).CombinedOutput(); err != nil {
				errs = append(errs, fmt.Sprintf("%s -D FORWARD %s: %s", bin, strings.Join(legacy, " "), strings.TrimSpace(string(out))))
			} else {
				applied = append(applied, bin+" -D FORWARD "+strings.Join(legacy, " "))
			}
		}
		if forwardPolicyIsDrop(bin) {
			continue
		}
		if out, err := exec.Command(path, "-P", "FORWARD", "DROP").CombinedOutput(); err != nil {
			errs = append(errs, fmt.Sprintf("%s -P FORWARD DROP: %s", bin, strings.TrimSpace(string(out))))
			continue
		}
		applied = append(applied, bin+" -P FORWARD DROP")
	}
	if len(errs) > 0 {
		return applied, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return applied, nil
}

func loadForwardPolicyState() ForwardPolicyState {
	var st ForwardPolicyState
	if b, err := os.ReadFile(forwardPolicyStatePath); err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func forwardPolicyEnabled() bool {
	return loadForwardPolicyState().Enabled
}

func saveForwardPolicyState(iface string, ruleCount int) error {
	st := ForwardPolicyState{
		Enabled:   true,
		Iface:     iface,
		AppliedAt: time.Now().Format(time.RFC3339),
		Rules:     ruleCount,
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(forwardPolicyStatePath), 0o755); err != nil {
		return err
	}
	return atomicWriteFile(forwardPolicyStatePath, append(b, '\n'), 0o600)
}

func forwardPolicyUnit(binPath string) string {
	return fmt.Sprintf(`[Unit]
Description=m@m FORWARD allow-list hardening
After=network-online.target
Wants=network-online.target

[Service]
Type=oneshot
ExecStart="%s" -harden-forward
RemainAfterExit=yes

[Install]
WantedBy=multi-user.target
`, binPath)
}

// ensureForwardPolicyUnit makes the hardening persistent across reboots. It
// is only installed after the operator explicitly applies the policy.
func ensureForwardPolicyUnit(binPath string) error {
	if strings.TrimSpace(binPath) == "" {
		return fmt.Errorf("无法确定当前面板可执行文件路径")
	}
	unit := forwardPolicyUnit(binPath)
	if existing, err := os.ReadFile(forwardPolicyUnitPath); err == nil && string(existing) == unit {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(forwardPolicyUnitPath), 0o755); err != nil {
		return err
	}
	if err := atomicWriteFile(forwardPolicyUnitPath, []byte(unit), 0o644); err != nil {
		return err
	}
	if _, err := exec.LookPath("systemctl"); err != nil {
		return nil
	}
	if out, err := exec.Command("systemctl", "daemon-reload").CombinedOutput(); err != nil {
		return fmt.Errorf("systemctl daemon-reload 失败: %s", strings.TrimSpace(string(out)))
	}
	if out, err := exec.Command("systemctl", "enable", "mam-forward-policy.service").CombinedOutput(); err != nil {
		return fmt.Errorf("启用 mam-forward-policy.service 失败: %s", strings.TrimSpace(string(out)))
	}
	return nil
}
