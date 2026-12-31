package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var (
	mihomoSecretLine = regexp.MustCompile(`(?m)^secret:[ \t]*[^\n]*$`)
	mihomoController = regexp.MustCompile(`(?m)^external-controller:[ \t]*[^\n]*$`)
)

// mihomoSecretFromConfig reads a top-level secret from a Mihomo config.
// It intentionally ignores indented secret keys so nested structures are never
// mistaken for the API controller credential.
func mihomoSecretFromConfig(cfgText string) string {
	match := mihomoSecretLine.FindString(cfgText)
	if match == "" {
		return ""
	}
	value := strings.TrimSpace(strings.TrimPrefix(match, "secret:"))
	return strings.Trim(value, `"'`)
}

// setMihomoSecretInConfig replaces an existing top-level secret or inserts one
// after external-controller. The returned text is suitable for atomicWriteFile.
func setMihomoSecretInConfig(cfgText, secret string) string {
	line := fmt.Sprintf("secret: %q", secret)
	if loc := mihomoSecretLine.FindStringIndex(cfgText); loc != nil {
		return cfgText[:loc[0]] + line + cfgText[loc[1]:]
	}
	if loc := mihomoController.FindStringIndex(cfgText); loc != nil {
		rest := cfgText[loc[1]:]
		if strings.HasPrefix(rest, "\n") {
			return cfgText[:loc[1]] + "\n" + line + rest
		}
		return cfgText[:loc[1]] + "\n" + line + "\n" + rest
	}
	if cfgText != "" && !strings.HasSuffix(cfgText, "\n") {
		cfgText += "\n"
	}
	return cfgText + line + "\n"
}

// isPlaceholderMihomoSecret 判断种子/示例占位 secret：镜像种子曾烘焙已知
// 占位值，面板旧逻辑把它当真 secret 永不轮换。占位或过短（<16）一律首启
// 随机化；真随机 secret（64 位 hex）不受影响。
func isPlaceholderMihomoSecret(s string) bool {
	v := strings.ToLower(strings.TrimSpace(s))
	if len(v) < 16 {
		return true
	}
	for _, marker := range []string{"change-me", "changeme", "placeholder", "please-change", "default-secret", "example-secret"} {
		if strings.Contains(v, marker) {
			return true
		}
	}
	return false
}

// ensureMihomoControllerSecret returns the configured secret and, when the
// config has none (or only a known seed placeholder), generates and persists
// a random one with 0600 permissions. The running Mihomo process must be
// reloaded or restarted before it enforces a newly generated secret; the
// panel can already send it on subsequent calls.
func ensureMihomoControllerSecret(path string) (secret string, changed bool, err error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if strings.TrimSpace(*mihomoSecret) != "" {
			return *mihomoSecret, false, nil
		}
		return "", false, err
	}
	if existing := mihomoSecretFromConfig(string(raw)); existing != "" && !isPlaceholderMihomoSecret(existing) {
		// 配置文件是 secret 的主人（导入备份会换掉它）：面板内存值必须跟随，
		// 否则导入后 API 全 401、重启校验误判失败。
		return existing, existing != strings.TrimSpace(*mihomoSecret) && strings.TrimSpace(*mihomoSecret) != "", nil
	}
	generated := randomHex(32)
	updated := setMihomoSecretInConfig(string(raw), generated)
	if err := atomicWriteFile(path, []byte(updated), 0o600); err != nil {
		return "", false, err
	}
	return generated, true, nil
}
