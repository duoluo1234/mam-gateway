package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ============================================================================
// 手工单节点导入与自建节点库管理 (Manual Single-Node Import)
//   支持: vless:// · trojan:// · ss:// · vmess:// · hysteria2:// / hy2:// · tuic:// · anytls:// · socks5:// · http:// · Clash YAML
//   路由:
//     GET    /api/mam/nodes/manual
//     POST   /api/mam/nodes/manual        (支持单条或多行批量粘贴)
//     DELETE /api/mam/nodes/manual/{id}
// ============================================================================

const (
	manualNodesStateFile = "/etc/mam/manual-nodes.json"
	manualProviderName   = "manual-nodes"
	manualYAMLProvName   = "manual-yaml"
)

var manualNodesMu sync.Mutex

type ManualNodeItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Format    string `json:"format"` // "uri" | "yaml"
	Raw       string `json:"raw"`
	CreatedAt string `json:"created_at"`
}

type ManualNodesState struct {
	Items []ManualNodeItem `json:"items"`
}

func loadManualNodesState() ManualNodesState {
	raw, err := os.ReadFile(manualNodesStateFile)
	if err != nil {
		return ManualNodesState{Items: []ManualNodeItem{}}
	}
	var st ManualNodesState
	if json.Unmarshal(raw, &st) != nil || st.Items == nil {
		return ManualNodesState{Items: []ManualNodeItem{}}
	}
	return st
}

func saveManualNodesState(st ManualNodesState) error {
	if err := os.MkdirAll(filepath.Dir(manualNodesStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(manualNodesStateFile, append(b, '\n'), 0o600)
}

func detectManualNodeMeta(rawLine, customName string) (name, proto, format, normalized string, err error) {
	line := strings.TrimSpace(rawLine)
	if line == "" || strings.HasPrefix(line, "#") {
		return "", "", "", "", fmt.Errorf("空行")
	}
	if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "{") {
		format = "yaml"
		if strings.HasPrefix(line, "{") {
			line = "- " + line
		}
		proto = "YAML"
		name = strings.TrimSpace(customName)
		if name == "" {
			name = extractShareInputLabel(line)
		}
		if name == "" {
			name = fmt.Sprintf("自建节点-%d", time.Now().Unix()%10000)
		}
		return name, proto, format, line, nil
	}
	idx := strings.Index(line, "://")
	if idx <= 0 {
		return "", "", "", "", fmt.Errorf("无法识别的节点格式（需为 vless:// / trojan:// / ss:// / vmess:// / hy2:// / tuic:// 或 Clash YAML）")
	}
	scheme := strings.ToLower(strings.TrimSpace(line[:idx]))
	switch scheme {
	case "vless", "trojan", "ss", "vmess", "hysteria2", "hy2", "tuic", "anytls", "socks5", "socks", "http", "https", "wireguard", "snell":
		proto = strings.ToUpper(scheme)
	default:
		return "", "", "", "", fmt.Errorf("不支持的协议前缀: %s://", scheme)
	}
	format = "uri"
	name = strings.TrimSpace(customName)
	if name != "" && scheme != "vmess" {
		// Replace or append #fragment so Mihomo uses the user's custom name
		if hashIdx := strings.Index(line, "#"); hashIdx >= 0 {
			line = line[:hashIdx] + "#" + url.QueryEscape(name)
		} else {
			line = line + "#" + url.QueryEscape(name)
		}
	}
	if name == "" {
		name = extractShareInputLabel(line)
	}
	if name == "" {
		name = fmt.Sprintf("%s-%d", proto, time.Now().Unix()%10000)
	}
	return name, proto, format, line, nil
}

// validateSingleManualNode runs `mihomo -t` in an isolated temp dir to verify the node syntax before saving.
func validateSingleManualNode(format, rawLine string) error {
	bin := findMihomoBinary()
	if bin == "" {
		return nil // allow saving on dev machines without mihomo binary
	}
	tmpDir, err := os.MkdirTemp("", "mam-node-chk-*")
	if err != nil {
		return nil
	}
	defer os.RemoveAll(tmpDir)

	subPath := filepath.Join(tmpDir, "node.yaml")
	content := rawLine + "\n"
	if format == "yaml" {
		content = "proxies:\n  " + rawLine + "\n"
	}
	if err := os.WriteFile(subPath, []byte(content), 0o600); err != nil {
		return err
	}
	cfg := fmt.Sprintf("mixed-port: 0\nmode: rule\ndns:\n  enable: false\ntun:\n  enable: false\nproxy-providers:\n  chk:\n    type: file\n    path: %q\nproxy-groups:\n  - name: CHK\n    type: select\n    use: [chk]\nrules:\n  - MATCH,CHK\n", subPath)
	cfgPath := filepath.Join(tmpDir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		return err
	}
	cmd := exec.Command(bin, "-d", tmpDir, "-f", cfgPath, "-t")
	cmd.Env = append(os.Environ(), "SAFE_PATHS="+tmpDir)
	out, cerr := cmd.CombinedOutput()
	if cerr != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 260 {
			msg = msg[len(msg)-260:]
		}
		return fmt.Errorf("节点格式校验未通过: %s", msg)
	}
	return nil
}

func ensureFileProviderInConfig(cfgText, provName, relPath string, present bool) (string, error) {
	hasBlock := strings.Contains(cfgText, "\n  "+provName+":\n")
	out := cfgText
	if present && !hasBlock {
		idx := strings.Index(out, "\nproxy-groups:")
		if idx < 0 {
			return "", fmt.Errorf("proxy-groups section not found")
		}
		block := fmt.Sprintf(
			"  %s:\n    type: file\n    path: %s\n    health-check:\n      enable: true\n      url: http://cp.cloudflare.com/generate_204\n      interval: 300\n",
			provName, relPath,
		)
		// Ensure top-level proxy-providers: header exists (fresh installs may have none or `proxy-providers: {}`)
		out = strings.Replace(out, "\nproxy-providers: {}", "\nproxy-providers:", 1)
		if !strings.Contains(out[:idx], "\nproxy-providers:") && !strings.HasPrefix(out, "proxy-providers:") {
			block = "\nproxy-providers:\n" + block
		}
		idx = strings.Index(out, "\nproxy-groups:")
		out = out[:idx] + "\n" + strings.TrimRight(block, "\n") + out[idx:]
		out = updateRegionUseList(out, provName, true, "")
	} else if !present && hasBlock {
		// Remove provider block & unmount from region use lists
		lines := strings.Split(out, "\n")
		var next []string
		inProviders := false
		skipping := false
		for _, raw := range lines {
			trim := strings.TrimSpace(raw)
			if !strings.HasPrefix(raw, " ") && strings.HasSuffix(trim, ":") {
				inProviders = (trim == "proxy-providers:")
				skipping = false
				next = append(next, raw)
				continue
			}
			if inProviders {
				if strings.HasPrefix(raw, "  ") && !strings.HasPrefix(raw, "    ") && strings.HasSuffix(trim, ":") {
					skipping = (strings.TrimSuffix(trim, ":") == provName)
				}
				if skipping {
					continue
				}
			}
			next = append(next, raw)
		}
		out = updateRegionUseList(strings.Join(next, "\n"), provName, false, "")
	}
	return out, nil
}

func syncManualNodesToGateway(st ManualNodesState) error {
	mihomoTxnMu.Lock()
	defer mihomoTxnMu.Unlock()
	provDir := filepath.Join(filepath.Dir(*mihomoCfgPath), "providers")
	if err := os.MkdirAll(provDir, 0o755); err != nil {
		return err
	}
	var uriLines, yamlLines []string
	for _, it := range st.Items {
		if it.Format == "yaml" {
			yamlLines = append(yamlLines, "  "+strings.TrimSpace(it.Raw))
		} else {
			uriLines = append(uriLines, strings.TrimSpace(it.Raw))
		}
	}

	uriFile := filepath.Join(provDir, manualProviderName+".yaml")
	yamlFile := filepath.Join(provDir, manualYAMLProvName+".yaml")

	if len(uriLines) > 0 {
		if err := os.WriteFile(uriFile, []byte(strings.Join(uriLines, "\n")+"\n"), 0o600); err != nil {
			return err
		}
	} else {
		_ = os.Remove(uriFile)
	}
	if len(yamlLines) > 0 {
		if err := os.WriteFile(yamlFile, []byte("proxies:\n"+strings.Join(yamlLines, "\n")+"\n"), 0o600); err != nil {
			return err
		}
	} else {
		_ = os.Remove(yamlFile)
	}

	rawCfg, err := os.ReadFile(*mihomoCfgPath)
	if err != nil {
		return err
	}
	updated, err := ensureFileProviderInConfig(string(rawCfg), manualProviderName, "./providers/"+manualProviderName+".yaml", len(uriLines) > 0)
	if err != nil {
		return err
	}
	updated, err = ensureFileProviderInConfig(updated, manualYAMLProvName, "./providers/"+manualYAMLProvName+".yaml", len(yamlLines) > 0)
	if err != nil {
		return err
	}
	return applyConfigWithRollback(updated)
}

func handleManualNodesAPI(w http.ResponseWriter, r *http.Request) {
	sub := strings.TrimPrefix(r.URL.Path, "/api/mam/nodes/manual")
	sub = strings.TrimPrefix(sub, "/")

	switch {
	case sub == "" && r.Method == http.MethodGet:
		manualNodesMu.Lock()
		st := loadManualNodesState()
		manualNodesMu.Unlock()
		writeJSON(w, 200, map[string]any{
			"ok":    true,
			"items": st.Items,
			"count": len(st.Items),
		})

	case sub == "" && r.Method == http.MethodPost:
		var req struct {
			Raw  string `json:"raw"`
			Name string `json:"name"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请求 JSON 格式错误"})
			return
		}
		rawLines := strings.Split(strings.TrimSpace(req.Raw), "\n")
		var parsed []ManualNodeItem
		nowStr := time.Now().Format("2006-01-02 15:04:05")
		for idx, ln := range rawLines {
			ln = strings.TrimSpace(ln)
			if ln == "" || strings.HasPrefix(ln, "#") {
				continue
			}
			customNm := ""
			if len(rawLines) == 1 {
				customNm = req.Name
			}
			nm, proto, format, norm, err := detectManualNodeMeta(ln, customNm)
			if err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("第 %d 行解析失败：%s", idx+1, err.Error())})
				return
			}
			if err := validateSingleManualNode(format, norm); err != nil {
				writeJSON(w, 400, map[string]any{"ok": false, "error": fmt.Sprintf("第 %d 行 (%s) %s", idx+1, nm, err.Error())})
				return
			}
			parsed = append(parsed, ManualNodeItem{
				ID:        fmt.Sprintf("mn-%d-%d", time.Now().UnixMilli(), idx),
				Name:      nm,
				Protocol:  proto,
				Format:    format,
				Raw:       norm,
				CreatedAt: nowStr,
			})
		}
		if len(parsed) == 0 {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "请粘贴至少一条有效节点分享链接或 Clash YAML"})
			return
		}

		manualNodesMu.Lock()
		defer manualNodesMu.Unlock()
		st := loadManualNodesState()
		st.Items = append(st.Items, parsed...)
		if err := syncManualNodesToGateway(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "应用自建节点失败（已自动回滚）：" + err.Error()})
			return
		}
		if err := saveManualNodesState(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "保存节点记录失败：" + err.Error()})
			return
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"added":   len(parsed),
			"items":   st.Items,
			"message": fmt.Sprintf("成功导入 %d 条自建节点并已挂载至策略组", len(parsed)),
		})

	case sub != "" && r.Method == http.MethodDelete:
		manualNodesMu.Lock()
		defer manualNodesMu.Unlock()
		st := loadManualNodesState()
		var next []ManualNodeItem
		found := false
		for _, it := range st.Items {
			if it.ID == sub {
				found = true
				continue
			}
			next = append(next, it)
		}
		if !found {
			writeJSON(w, 404, map[string]any{"ok": false, "error": "未找到该自建节点"})
			return
		}
		st.Items = next
		if err := syncManualNodesToGateway(st); err != nil {
			writeJSON(w, 500, map[string]any{"ok": false, "error": "删除后重载失败：" + err.Error()})
			return
		}
		_ = saveManualNodesState(st)
		writeJSON(w, 200, map[string]any{"ok": true, "count": len(st.Items)})

	default:
		writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
	}
}
