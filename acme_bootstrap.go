package main

import (
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strings"
)

var acmeReleaseTagRe = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._-]{0,63}$`)
var acmeRelPathRe = regexp.MustCompile(`^(acme\.sh|dnsapi/dns_cf\.sh)$`)

// panelHomeDir resolves the service account's home even when systemd starts
// the panel without a HOME environment variable.
func panelHomeDir() string {
	if h, err := os.UserHomeDir(); err == nil && strings.TrimSpace(h) != "" {
		return h
	}
	if u, err := user.Current(); err == nil && strings.TrimSpace(u.HomeDir) != "" {
		return u.HomeDir
	}
	return "/root"
}

func envWithHome(env []string, home string) []string {
	out := make([]string, 0, len(env)+1)
	found := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "HOME=") {
			out = append(out, "HOME="+home)
			found = true
		} else {
			out = append(out, kv)
		}
	}
	if !found {
		out = append(out, "HOME="+home)
	}
	return out
}

// gitBlobSHA1 computes the Git object ID of a file blob. GitHub's contents API
// exposes this digest for the acme.sh script at a fixed release tag; acme.sh
// does not publish binary release assets or independent checksum files.
func gitBlobSHA1(raw []byte) string {
	h := sha1.New()
	fmt.Fprintf(h, "blob %d\x00", len(raw))
	_, _ = h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

// decodeVerifiedAcmeFile parses a GitHub contents API response and verifies
// that the decoded bytes match both the reported size and Git blob digest.
func decodeVerifiedAcmeFile(b []byte) ([]byte, error) {
	var meta struct {
		SHA      string `json:"sha"`
		Size     int    `json:"size"`
		Encoding string `json:"encoding"`
		Content  string `json:"content"`
	}
	if err := json.Unmarshal(b, &meta); err != nil {
		return nil, fmt.Errorf("解析 acme.sh 官方文件响应失败: %w", err)
	}
	if meta.Encoding != "base64" || meta.Size <= 0 || meta.SHA == "" {
		return nil, fmt.Errorf("acme.sh 官方文件响应缺少内容或摘要")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(meta.Content, "\n", ""))
	if err != nil {
		return nil, fmt.Errorf("解码 acme.sh 官方文件失败: %w", err)
	}
	if len(raw) != meta.Size {
		return nil, fmt.Errorf("acme.sh 官方文件大小不匹配（期望 %d，实际 %d）", meta.Size, len(raw))
	}
	if got := gitBlobSHA1(raw); got != strings.ToLower(meta.SHA) {
		return nil, fmt.Errorf("acme.sh 官方文件摘要不匹配（期望 %s，实际 %s），已中止安装", meta.SHA, got)
	}
	return raw, nil
}

// fetchVerifiedAcmeFile downloads one acme.sh source file pinned to an
// upstream release tag and verifies its size and Git blob digest.
func fetchVerifiedAcmeFile(tag, relPath string) ([]byte, error) {
	tag = strings.TrimSpace(tag)
	if !acmeReleaseTagRe.MatchString(tag) {
		return nil, fmt.Errorf("acme.sh 上游标签不合法")
	}
	if !acmeRelPathRe.MatchString(relPath) {
		return nil, fmt.Errorf("acme.sh 文件路径不合法")
	}
	b, err := ghGetJSON("https://api.github.com/repos/acmesh-official/acme.sh/contents/" + relPath + "?ref=" + url.QueryEscape(tag))
	if err != nil {
		return nil, fmt.Errorf("获取 acme.sh 官方文件 %s 失败: %w", relPath, err)
	}
	return decodeVerifiedAcmeFile(b)
}

func fetchVerifiedAcmeScript(tag string) ([]byte, error) {
	return fetchVerifiedAcmeFile(tag, "acme.sh")
}

// installAcmeShVerified replaces the former `curl get.acme.sh | sh` bootstrap
// with a pinned, verified download that is installed from a local tree.
func installAcmeShVerified(ctx context.Context, email, acmeBin string) error {
	relRaw, err := ghGetJSON("https://api.github.com/repos/acmesh-official/acme.sh/releases/latest")
	if err != nil {
		return fmt.Errorf("查询 acme.sh 官方版本失败: %w", err)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.Unmarshal(relRaw, &rel); err != nil || strings.TrimSpace(rel.TagName) == "" {
		return fmt.Errorf("解析 acme.sh 官方 Release 响应失败")
	}
	script, err := fetchVerifiedAcmeFile(rel.TagName, "acme.sh")
	if err != nil {
		return err
	}
	plugin, err := fetchVerifiedAcmeFile(rel.TagName, "dnsapi/dns_cf.sh")
	if err != nil {
		return err
	}
	if !strings.HasPrefix(string(script), "#!/") {
		return fmt.Errorf("acme.sh 官方脚本格式异常")
	}
	if !strings.HasPrefix(string(plugin), "#!/") {
		return fmt.Errorf("acme.sh 官方 dns_cf 插件格式异常")
	}
	dir, err := os.MkdirTemp("", "mam-acme-install-*")
	if err != nil {
		return fmt.Errorf("创建 acme.sh 临时目录失败: %w", err)
	}
	defer os.RemoveAll(dir)
	if err := os.MkdirAll(filepath.Join(dir, "dnsapi"), 0o700); err != nil {
		return fmt.Errorf("创建 acme.sh 插件目录失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "acme.sh"), script, 0o700); err != nil {
		return fmt.Errorf("写入 acme.sh 临时脚本失败: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dnsapi", "dns_cf.sh"), plugin, 0o600); err != nil {
		return fmt.Errorf("写入 acme.sh 临时插件失败: %w", err)
	}
	cmd := exec.CommandContext(ctx, "sh", "acme.sh", "--install", "-m", email)
	cmd.Dir = dir
	cmd.Env = envWithHome(os.Environ(), filepath.Dir(filepath.Dir(acmeBin)))
	out, ierr := cmd.CombinedOutput()
	if ierr != nil {
		msg := strings.TrimSpace(string(out))
		if len(msg) > 400 {
			msg = msg[len(msg)-400:]
		}
		return fmt.Errorf("自动安装 acme.sh 失败: %s", msg)
	}
	if _, err := os.Stat(acmeBin); err != nil {
		return fmt.Errorf("acme.sh 安装后未找到可执行脚本: %w", err)
	}
	return nil
}
