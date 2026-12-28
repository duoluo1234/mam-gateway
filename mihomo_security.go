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

// ensureMihomoControllerSecret returns the configured secret and, when the
// config has none, generates and persists one with 0600 permissions. The
// running Mihomo process must be reloaded or restarted before it enforces a
// newly generated secret; the panel can already send it on subsequent calls.
func ensureMihomoControllerSecret(path string) (secret string, changed bool, err error) {
	if strings.TrimSpace(*mihomoSecret) != "" {
		return *mihomoSecret, false, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", false, err
	}
	if existing := mihomoSecretFromConfig(string(raw)); existing != "" {
		return existing, false, nil
	}
	generated := randomHex(32)
	updated := setMihomoSecretInConfig(string(raw), generated)
	if err := atomicWriteFile(path, []byte(updated), 0o600); err != nil {
		return "", false, err
	}
	return generated, true, nil
}
