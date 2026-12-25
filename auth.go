package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	authConfigPath   = "/etc/mam/auth.json"
	authCookieName   = "mam_session"
	authSessionTTL   = 7 * 24 * time.Hour
	authHashRounds   = 120000
	authMaxFailCount = 8
	authFailWindow   = 10 * time.Minute
)

type panelAuthConfig struct {
	Enabled       bool   `json:"enabled"`
	Username      string `json:"username"`
	PasswordSalt  string `json:"password_salt"`
	PasswordHash  string `json:"password_hash"`
	SessionSecret string `json:"session_secret"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

type authFailRecord struct {
	Count int
	Until time.Time
}

var (
	authMu        sync.Mutex
	authFails     = map[string]*authFailRecord{}
	authPathOverride string
)

func getAuthConfigPath() string {
	if authPathOverride != "" {
		return authPathOverride
	}
	return authConfigPath
}

func loadAuthConfigLocked() panelAuthConfig {
	p := getAuthConfigPath()
	b, err := os.ReadFile(p)
	if err != nil {
		return panelAuthConfig{Username: "admin"}
	}
	var cfg panelAuthConfig
	if json.Unmarshal(b, &cfg) != nil {
		return panelAuthConfig{Username: "admin"}
	}
	if cfg.Username == "" {
		cfg.Username = "admin"
	}
	return cfg
}

func saveAuthConfigLocked(cfg panelAuthConfig) error {
	p := getAuthConfigPath()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	cfg.UpdatedAt = time.Now().Format(time.RFC3339)
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, b, 0o600)
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func derivePasswordHash(password, salt string) string {
	// Iterated HMAC-SHA256 key stretching using stdlib only
	mac := hmac.New(sha256.New, []byte(salt))
	mac.Write([]byte(password))
	sum := mac.Sum(nil)
	for i := 0; i < authHashRounds; i++ {
		h := sha256.New()
		h.Write(sum)
		h.Write([]byte(salt))
		sum = h.Sum(sum[:0])
	}
	return hex.EncodeToString(sum)
}

func signSessionToken(username, secret string, exp int64) string {
	payload := fmt.Sprintf("%s|%d", username, exp)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	sig := hex.EncodeToString(mac.Sum(nil))
	return payload + "|" + sig
}

func verifySessionToken(token, secret string) (string, bool) {
	if token == "" || secret == "" {
		return "", false
	}
	parts := strings.Split(token, "|")
	if len(parts) != 3 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return "", false
	}
	expected := signSessionToken(parts[0], secret, exp)
	if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) != 1 {
		return "", false
	}
	return parts[0], true
}

func isRequestAuthenticated(r *http.Request, cfg panelAuthConfig) bool {
	if !cfg.Enabled {
		return true
	}
	if c, err := r.Cookie(authCookieName); err == nil {
		if _, ok := verifySessionToken(c.Value, cfg.SessionSecret); ok {
			return true
		}
	}
	if authz := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(authz, "Bearer ") {
		tok := strings.TrimSpace(strings.TrimPrefix(authz, "Bearer "))
		if _, ok := verifySessionToken(tok, cfg.SessionSecret); ok {
			return true
		}
	}
	return false
}

func isAuthEnabledAndVerified(r *http.Request) bool {
	authMu.Lock()
	cfg := loadAuthConfigLocked()
	authMu.Unlock()
	return cfg.Enabled && isRequestAuthenticated(r, cfg)
}

func clientRemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		// Always allow auth endpoints, MCP (has own bearer token), and static UI assets
		if strings.HasPrefix(p, "/api/mam/auth/") || p == "/mcp" {
			next.ServeHTTP(w, r)
			return
		}
		needsAuth := strings.HasPrefix(p, "/api/mam/") || strings.HasPrefix(p, "/api/v1/")
		if !needsAuth {
			next.ServeHTTP(w, r)
			return
		}
		authMu.Lock()
		cfg := loadAuthConfigLocked()
		authMu.Unlock()
		if !cfg.Enabled {
			next.ServeHTTP(w, r)
			return
		}
		if !isRequestAuthenticated(r, cfg) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":            false,
				"error":         "未登录或会话已过期，请先登录 m@m 管理面板",
				"auth_required": true,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	authMu.Lock()
	cfg := loadAuthConfigLocked()
	authMu.Unlock()
	loggedIn := isRequestAuthenticated(r, cfg)
	writeJSON(w, 200, map[string]any{
		"ok":        true,
		"enabled":   cfg.Enabled,
		"logged_in": loggedIn,
		"username":  cfg.Username,
	})
}

func handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	ip := clientRemoteIP(r)
	authMu.Lock()
	if rec, ok := authFails[ip]; ok && time.Now().Before(rec.Until) && rec.Count >= authMaxFailCount {
		authMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"ok": false, "error": "登录失败次数过多，请 10 分钟后再试"})
		return
	}
	cfg := loadAuthConfigLocked()
	authMu.Unlock()

	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if !cfg.Enabled {
		writeJSON(w, 200, map[string]any{"ok": true, "enabled": false, "logged_in": true})
		return
	}
	u := strings.TrimSpace(body.Username)
	if u == "" {
		u = "admin"
	}
	gotHash := derivePasswordHash(body.Password, cfg.PasswordSalt)
	if u != cfg.Username || subtle.ConstantTimeCompare([]byte(gotHash), []byte(cfg.PasswordHash)) != 1 {
		authMu.Lock()
		rec := authFails[ip]
		if rec == nil || time.Now().After(rec.Until) {
			rec = &authFailRecord{Count: 0, Until: time.Now().Add(authFailWindow)}
			authFails[ip] = rec
		}
		rec.Count++
		authMu.Unlock()
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "用户名或密码错误"})
		return
	}
	authMu.Lock()
	delete(authFails, ip)
	authMu.Unlock()
	exp := time.Now().Add(authSessionTTL).Unix()
	tok := signSessionToken(cfg.Username, cfg.SessionSecret, exp)
	setSessionCookie(w, tok, int(authSessionTTL.Seconds()))
	writeJSON(w, 200, map[string]any{"ok": true, "logged_in": true, "username": cfg.Username})
}

func handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	setSessionCookie(w, "", -1)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Username    string `json:"username"`
		OldPassword string `json:"old_password"`
		Password    string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if len(body.Password) < 6 {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "密码长度至少 6 位"})
		return
	}
	authMu.Lock()
	defer authMu.Unlock()
	cfg := loadAuthConfigLocked()
	if cfg.Enabled {
		if !isRequestAuthenticated(r, cfg) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录后再修改密码"})
			return
		}
		if body.OldPassword != "" {
			oldH := derivePasswordHash(body.OldPassword, cfg.PasswordSalt)
			if subtle.ConstantTimeCompare([]byte(oldH), []byte(cfg.PasswordHash)) != 1 {
				writeJSON(w, 400, map[string]any{"ok": false, "error": "原密码不正确"})
				return
			}
		}
	}
	u := strings.TrimSpace(body.Username)
	if u == "" {
		u = cfg.Username
		if u == "" {
			u = "admin"
		}
	}
	salt := randomHex(16)
	secret := randomHex(32)
	cfg = panelAuthConfig{
		Enabled:       true,
		Username:      u,
		PasswordSalt:  salt,
		PasswordHash:  derivePasswordHash(body.Password, salt),
		SessionSecret: secret,
	}
	if err := saveAuthConfigLocked(cfg); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	exp := time.Now().Add(authSessionTTL).Unix()
	tok := signSessionToken(cfg.Username, cfg.SessionSecret, exp)
	setSessionCookie(w, tok, int(authSessionTTL.Seconds()))
	writeJSON(w, 200, map[string]any{"ok": true, "enabled": true, "username": cfg.Username})
}

func handleAuthDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	authMu.Lock()
	defer authMu.Unlock()
	cfg := loadAuthConfigLocked()
	if cfg.Enabled && !isRequestAuthenticated(r, cfg) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录后再关闭鉴权"})
		return
	}
	cfg.Enabled = false
	if err := saveAuthConfigLocked(cfg); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	setSessionCookie(w, "", -1)
	writeJSON(w, 200, map[string]any{"ok": true, "enabled": false})
}
