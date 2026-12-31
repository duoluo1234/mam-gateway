package main

import (
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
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
	authKDFPBKDF2    = "pbkdf2-sha256"
	authPBKDF2Iter   = 600000
	minAuthPassword  = 8
)

type panelAuthConfig struct {
	Enabled       bool   `json:"enabled"`
	Username      string `json:"username"`
	PasswordSalt  string `json:"password_salt"`
	PasswordHash  string `json:"password_hash"`
	SessionSecret string `json:"session_secret"`
	KDF           string `json:"kdf,omitempty"`
	KDFIterations int    `json:"kdf_iterations,omitempty"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

type authFailRecord struct {
	Count int
	Until time.Time
}

var (
	authMu           sync.Mutex
	authFails        = map[string]*authFailRecord{}
	authPathOverride string
	// bootstrapEnvConsumed makes MAM_BOOTSTRAP_TOKEN one-time per process:
	// after a successful setup the env value is unset and never honoured
	// again, even if the panel is later disabled.
	bootstrapEnvConsumed bool
)

func getAuthConfigPath() string {
	if authPathOverride != "" {
		return authPathOverride
	}
	return authConfigPath
}

func getBootstrapTokenPath() string {
	return filepath.Join(filepath.Dir(getAuthConfigPath()), ".bootstrap-token")
}

// readExistingBootstrapTokenLocked reads the existing bootstrap token (or env override)
// without creating a new token file on disk. Used when auth.json already exists.
func bootstrapEnvTokenLocked() string {
	if bootstrapEnvConsumed {
		return ""
	}
	if envTok := strings.TrimSpace(os.Getenv("MAM_BOOTSTRAP_TOKEN")); len(envTok) >= 12 {
		return envTok
	}
	return ""
}

// consumeBootstrapTokenLocked burns both bootstrap sources after a
// successful setup: the file token is removed and the env token is
// marked consumed (and unset so child processes do not inherit it).
func consumeBootstrapTokenLocked() {
	if strings.TrimSpace(os.Getenv("MAM_BOOTSTRAP_TOKEN")) != "" {
		bootstrapEnvConsumed = true
		_ = os.Unsetenv("MAM_BOOTSTRAP_TOKEN")
	}
	_ = os.Remove(getBootstrapTokenPath())
}

// bootstrapTokenMatchesLocked reports whether a presented token equals
// the currently valid (unconsumed) bootstrap token, without creating one.
func bootstrapTokenMatchesLocked(got string) bool {
	got = strings.TrimSpace(got)
	if got == "" {
		return false
	}
	expected := readExistingBootstrapTokenLocked()
	return expected != "" && subtle.ConstantTimeCompare([]byte(got), []byte(expected)) == 1
}

func readExistingBootstrapTokenLocked() string {
	if envTok := bootstrapEnvTokenLocked(); envTok != "" {
		return envTok
	}
	b, err := os.ReadFile(getBootstrapTokenPath())
	if err != nil {
		return ""
	}
	tok := strings.TrimSpace(string(b))
	if strings.HasPrefix(tok, "v2:") && len(tok) >= 15 {
		return tok
	}
	return ""
}

// ensureBootstrapTokenLocked returns the one-time setup token for fresh installations
// where auth.json does not yet exist. Can be overridden via MAM_BOOTSTRAP_TOKEN env.
func ensureBootstrapTokenLocked() string {
	if envTok := bootstrapEnvTokenLocked(); envTok != "" {
		return envTok
	}
	p := getBootstrapTokenPath()
	if b, err := os.ReadFile(p); err == nil {
		if tok := strings.TrimSpace(string(b)); strings.HasPrefix(tok, "v2:") && len(tok) >= 15 {
			return tok
		}
		// Legacy token without v2: prefix (from older versions that logged token): rotate immediately
	}
	tok := "v2:" + randomHex(12)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := atomicWriteFile(p, []byte(tok+"\n"), 0o600); err == nil {
		log.Printf("[auth] 首次启动尚未设置管理员密码，一次性引导码已安全写入 %s (权限 0600，请从本机读取)", p)
	}
	return tok
}

const authFailsMaxEntries = 10000

// pruneAuthFailsLocked drops expired records so the map cannot grow
// unboundedly under a spray of distinct source IPs.
func pruneAuthFailsLocked(now time.Time) {
	for ip, rec := range authFails {
		if rec == nil || now.After(rec.Until) {
			delete(authFails, ip)
		}
	}
}

func checkAuthRateLimitLocked(ip string) bool {
	now := time.Now()
	if rec, ok := authFails[ip]; ok {
		if now.After(rec.Until) {
			delete(authFails, ip)
		} else if rec.Count >= authMaxFailCount {
			return false
		}
	}
	if len(authFails) > 1024 {
		pruneAuthFailsLocked(now)
	}
	return true
}

// authRetryAfterSecondsLocked returns seconds until the lockout lifts.
func authRetryAfterSecondsLocked(ip string) int {
	if rec, ok := authFails[ip]; ok {
		if d := time.Until(rec.Until); d > 0 {
			secs := int(d.Seconds()) + 1
			if secs < 1 {
				secs = 1
			}
			return secs
		}
	}
	return int(authFailWindow.Seconds())
}

func writeAuthRateLimited(w http.ResponseWriter, retryAfter int, msg string) {
	if retryAfter < 1 {
		retryAfter = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"ok": false, "error": msg, "retry_after": retryAfter,
	})
}

func recordAuthFailureLocked(ip string) {
	now := time.Now()
	rec := authFails[ip]
	if rec == nil || now.After(rec.Until) {
		if rec == nil && len(authFails) >= authFailsMaxEntries {
			pruneAuthFailsLocked(now)
			if len(authFails) >= authFailsMaxEntries {
				return // map full of live records; do not grow further
			}
		}
		rec = &authFailRecord{Count: 0, Until: now.Add(authFailWindow)}
		authFails[ip] = rec
	}
	rec.Count++
}

func loadAuthConfigLocked() panelAuthConfig {
	p := getAuthConfigPath()
	b, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return panelAuthConfig{Username: "admin"}
		}
		// Fail-closed: if auth.json exists but cannot be read, lock down access instead of failing open
		return panelAuthConfig{Enabled: true, Username: "admin"}
	}
	var cfg panelAuthConfig
	if json.Unmarshal(b, &cfg) != nil {
		// Fail-closed: corrupted auth.json must not disable authentication
		return panelAuthConfig{Enabled: true, Username: "admin"}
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
	return atomicWriteFile(p, b, 0o600)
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

func derivePasswordHashPBKDF2(password, saltHex string, iterations int) string {
	salt, err := hex.DecodeString(saltHex)
	if err != nil {
		return ""
	}
	if iterations <= 0 {
		iterations = authPBKDF2Iter
	}
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	if err != nil {
		return ""
	}
	return hex.EncodeToString(key)
}

func newPasswordCredentials(password string) (salt, hash, kdf string, iterations int) {
	salt = randomHex(16)
	iterations = authPBKDF2Iter
	kdf = authKDFPBKDF2
	hash = derivePasswordHashPBKDF2(password, salt, iterations)
	return salt, hash, kdf, iterations
}

func verifyPanelPassword(cfg panelAuthConfig, password string) bool {
	switch cfg.KDF {
	case "", authKDFPBKDF2:
		var got string
		if cfg.KDF == authKDFPBKDF2 {
			got = derivePasswordHashPBKDF2(password, cfg.PasswordSalt, cfg.KDFIterations)
		} else {
			got = derivePasswordHash(password, cfg.PasswordSalt)
		}
		return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(cfg.PasswordHash)) == 1
	default:
		return false
	}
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

var (
	trustedProxyOnce sync.Once
	trustedProxyNets []*net.IPNet
)

func trustedProxyNetworks() []*net.IPNet {
	trustedProxyOnce.Do(func() {
		for _, raw := range strings.Split(*trustedProxies, ",") {
			raw = strings.TrimSpace(raw)
			if raw == "" {
				continue
			}
			if ip := net.ParseIP(raw); ip != nil {
				bits := 128
				if ip.To4() != nil {
					bits = 32
					ip = ip.To4()
				}
				trustedProxyNets = append(trustedProxyNets, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
				continue
			}
			if _, network, err := net.ParseCIDR(raw); err == nil && network != nil {
				trustedProxyNets = append(trustedProxyNets, network)
			}
		}
	})
	return trustedProxyNets
}

func isTrustedProxyIP(ipStr string) bool {
	ip := net.ParseIP(strings.TrimSpace(ipStr))
	if ip == nil {
		return false
	}
	for _, network := range trustedProxyNetworks() {
		if network.Contains(ip) {
			return true
		}
	}
	return false
}

func clientRemoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if isTrustedProxyIP(host) {
		// Walk X-Forwarded-For right-to-left skipping trusted proxies to resist spoofed left-most headers
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); forwarded != "" {
			parts := strings.Split(forwarded, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				cand := strings.TrimSpace(parts[i])
				if net.ParseIP(cand) == nil {
					continue
				}
				if !isTrustedProxyIP(cand) {
					return cand
				}
			}
		}
		for _, header := range []string{"X-Real-IP", "CF-Connecting-IP"} {
			if value := strings.TrimSpace(r.Header.Get(header)); net.ParseIP(value) != nil {
				return value
			}
		}
	}
	return host
}

type AuditLogEntry struct {
	Time       string `json:"time"`
	TS         int64  `json:"ts"`
	IP         string `json:"ip"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Status     int    `json:"status"`
	DurationMs int64  `json:"duration_ms"`
}

var (
	auditMu      sync.Mutex
	auditRing    []AuditLogEntry
	auditLogFile = "/var/lib/mam/audit.log"
)

type statusCaptureWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusCaptureWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

func normalizeHostPortForOrigin(hostport, scheme string) string {
	h := strings.ToLower(strings.TrimSpace(hostport))
	if h == "" {
		return ""
	}
	host, port, err := net.SplitHostPort(h)
	if err != nil {
		return strings.Trim(h, "[]")
	}
	host = strings.Trim(host, "[]")
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") || port == "" {
		return host
	}
	return net.JoinHostPort(host, port)
}

func isSameOriginRequest(r *http.Request) bool {
	// Block explicit cross-site fetches from modern browsers
	if sfs := strings.ToLower(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site"))); sfs == "cross-site" {
		return false
	}
	reqScheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		reqScheme = "https"
	}
	reqHost := normalizeHostPortForOrigin(r.Host, reqScheme)
	if reqHost == "" {
		return true
	}
	if orig := strings.TrimSpace(r.Header.Get("Origin")); orig != "" {
		if orig == "null" {
			return false
		}
		u, err := url.Parse(orig)
		if err != nil || u.Host == "" {
			return false
		}
		return normalizeHostPortForOrigin(u.Host, strings.ToLower(u.Scheme)) == reqHost
	}
	if ref := strings.TrimSpace(r.Header.Get("Referer")); ref != "" {
		u, err := url.Parse(ref)
		if err != nil || u.Host == "" {
			return false
		}
		return normalizeHostPortForOrigin(u.Host, strings.ToLower(u.Scheme)) == reqHost
	}
	return true
}

func appendAuditLog(e AuditLogEntry) {
	auditMu.Lock()
	auditRing = append(auditRing, e)
	if len(auditRing) > 200 {
		auditRing = auditRing[len(auditRing)-200:]
	}
	if err := os.MkdirAll(filepath.Dir(auditLogFile), 0o755); err == nil {
		if fi, err := os.Stat(auditLogFile); err == nil && fi.Size() > 1024*1024 {
			_ = os.Rename(auditLogFile, auditLogFile+".1")
		}
		if f, err := os.OpenFile(auditLogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
			line := fmt.Sprintf("%s ip=%s %s %s status=%d dur=%dms\n", e.Time, e.IP, e.Method, e.Path, e.Status, e.DurationMs)
			_, _ = f.WriteString(line)
			_ = f.Close()
		}
	}
	auditMu.Unlock()
}

func handleAuditLogs(w http.ResponseWriter, r *http.Request) {
	auditMu.Lock()
	out := make([]AuditLogEntry, len(auditRing))
	for i := range auditRing {
		out[len(auditRing)-1-i] = auditRing[i]
	}
	auditMu.Unlock()
	writeJSON(w, 200, map[string]any{"ok": true, "entries": out, "count": len(out)})
}

func sanitizeAuditField(s string) string {
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 256 {
		s = s[:256]
	}
	return s
}

func isBinaryUploadPath(p string) bool {
	return p == "/api/mam/panel/upgrade" ||
		p == "/api/mam/kernel/upload" ||
		p == "/api/mam/singbox/upload" ||
		p == "/api/mam/mosdns/upload" ||
		p == "/api/mam/snapshots/import"
}

func isAuthFileMissingLocked() bool {
	b, err := os.ReadFile(getAuthConfigPath())
	if err != nil {
		// Missing or unreadable: require the local bootstrap token instead of
		// silently disabling authentication or permanently locking the panel.
		return true
	}
	var cfg panelAuthConfig
	if json.Unmarshal(b, &cfg) != nil {
		return true
	}
	// An enabled configuration without usable credentials is corrupt. Treat it
	// like a fresh install so an operator with local access can re-initialize
	// using the bootstrap token, while remote clients still cannot take over.
	if cfg.Enabled && (cfg.PasswordSalt == "" || cfg.PasswordHash == "" || cfg.SessionSecret == "" ||
		(cfg.KDF != "" && cfg.KDF != authKDFPBKDF2)) {
		return true
	}
	return false
}

func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Baseline security headers for panel UI & APIs
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob: https:; connect-src 'self' https:; font-src 'self' data:; object-src 'none'; base-uri 'self'; frame-ancestors 'none'; form-action 'self'")
		if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}

		p := r.URL.Path
		cleanPath := sanitizeAuditField(p)
		isWrite := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions

		// Enforce strict request body limit by route allowlist (never trust Content-Type header)
		if isWrite {
			if isBinaryUploadPath(p) {
				r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
			} else {
				r.Body = http.MaxBytesReader(w, r.Body, 4<<20)
			}
		}

		// CSRF protection on all state-changing API calls (except /mcp which enforces its own Bearer token)
		if isWrite && p != "/mcp" && (strings.HasPrefix(p, "/api/mam/") || strings.HasPrefix(p, "/api/v1/")) {
			if !isSameOriginRequest(r) {
				appendAuditLog(AuditLogEntry{
					Time:   time.Now().Format("2006-01-02 15:04:05"),
					TS:     time.Now().Unix(),
					IP:     clientRemoteIP(r),
					Method: r.Method,
					Path:   cleanPath,
					Status: http.StatusForbidden,
				})
				writeJSON(w, http.StatusForbidden, map[string]any{
					"ok":    false,
					"error": "跨站请求已被拦截 (CSRF Origin/Referer 校验失败)",
				})
				return
			}
		}

		// Always allow health probe, auth endpoints, MCP (has own bearer token), and static UI assets
		if p == "/api/mam/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(p, "/api/mam/auth/") || p == "/mcp" {
			if isWrite && strings.HasPrefix(p, "/api/mam/") {
				t0 := time.Now()
				sw := &statusCaptureWriter{ResponseWriter: w, status: 200}
				next.ServeHTTP(sw, r)
				appendAuditLog(AuditLogEntry{
					Time:       t0.Format("2006-01-02 15:04:05"),
					TS:         t0.Unix(),
					IP:         clientRemoteIP(r),
					Method:     r.Method,
					Path:       cleanPath,
					Status:     sw.status,
					DurationMs: time.Since(t0).Milliseconds(),
				})
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		needsAuth := strings.HasPrefix(p, "/api/mam/") || strings.HasPrefix(p, "/api/v1/")
		if !needsAuth {
			next.ServeHTTP(w, r)
			return
		}
		authMu.Lock()
		missing := isAuthFileMissingLocked()
		if missing {
			ensureBootstrapTokenLocked()
		}
		cfg := loadAuthConfigLocked()
		authMu.Unlock()
		if missing {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":             false,
				"error":          "首次使用请先设置管理员密码",
				"auth_required":  true,
				"setup_required": true,
			})
			return
		}
		if cfg.Enabled && !isRequestAuthenticated(r, cfg) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{
				"ok":            false,
				"error":         "未登录或会话已过期，请先登录 m@m 管理面板",
				"auth_required": true,
			})
			return
		}
		if isWrite {
			t0 := time.Now()
			sw := &statusCaptureWriter{ResponseWriter: w, status: 200}
			next.ServeHTTP(sw, r)
			appendAuditLog(AuditLogEntry{
				Time:       t0.Format("2006-01-02 15:04:05"),
				TS:         t0.Unix(),
				IP:         clientRemoteIP(r),
				Method:     r.Method,
				Path:       cleanPath,
				Status:     sw.status,
				DurationMs: time.Since(t0).Milliseconds(),
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, maxAge int) {
	isHTTPS := r != nil && (r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https"))
	http.SetCookie(w, &http.Cookie{
		Name:     authCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

func handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	authMu.Lock()
	missing := isAuthFileMissingLocked()
	if missing {
		ensureBootstrapTokenLocked()
	}
	cfg := loadAuthConfigLocked()
	authMu.Unlock()
	if missing {
		writeJSON(w, 200, map[string]any{
			"ok":                true,
			"enabled":           false,
			"logged_in":         false,
			"setup_required":    true,
			"username":          "admin",
			"openwrt":           routerIsOpenWrt(),
			"root_password_set": rootPasswordSet(),
		})
		return
	}
	loggedIn := isRequestAuthenticated(r, cfg)
	writeJSON(w, 200, map[string]any{
		"ok":                true,
		"enabled":           cfg.Enabled,
		"logged_in":         loggedIn,
		"setup_required":    false,
		"username":          cfg.Username,
		"openwrt":           routerIsOpenWrt(),
		"root_password_set": rootPasswordSet(),
	})
}

func handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}

	ip := clientRemoteIP(r)
	authMu.Lock()
	if !checkAuthRateLimitLocked(ip) {
		retryAfter := authRetryAfterSecondsLocked(ip)
		authMu.Unlock()
		writeAuthRateLimited(w, retryAfter, "登录失败次数过多，请稍后再试")
		return
	}
	missing := isAuthFileMissingLocked()
	cfg := loadAuthConfigLocked()
	// 在解锁执行 PBKDF2 前预占一次尝试计数，防止高并发登录请求绕过 8 次/10 分钟限速；
	// 仅在启用鉴权且非首次初始化时预占，登录成功会立即清零。
	preCharged := false
	if !missing && cfg.Enabled {
		recordAuthFailureLocked(ip)
		preCharged = true
	}
	authMu.Unlock()

	if missing {
		writeJSON(w, http.StatusUnauthorized, map[string]any{
			"ok":             false,
			"error":          "首次使用请先设置管理员密码",
			"setup_required": true,
		})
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
	userOK := subtle.ConstantTimeCompare([]byte(u), []byte(cfg.Username)) == 1
	passOK := verifyPanelPassword(cfg, body.Password)
	if !userOK || !passOK {
		if !preCharged {
			authMu.Lock()
			recordAuthFailureLocked(ip)
			authMu.Unlock()
		}
		writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "用户名或密码错误"})
		return
	}
	authMu.Lock()
	delete(authFails, ip)
	if cfg.KDF != authKDFPBKDF2 {
		salt, hash, kdf, iterations := newPasswordCredentials(body.Password)
		cfg.PasswordSalt = salt
		cfg.PasswordHash = hash
		cfg.KDF = kdf
		cfg.KDFIterations = iterations
		if err := saveAuthConfigLocked(cfg); err != nil {
			authMu.Unlock()
			writeJSON(w, 500, map[string]any{"ok": false, "error": "口令存储升级失败: " + err.Error()})
			return
		}
	}
	authMu.Unlock()
	exp := time.Now().Add(authSessionTTL).Unix()
	tok := signSessionToken(cfg.Username, cfg.SessionSecret, exp)
	setSessionCookie(w, r, tok, int(authSessionTTL.Seconds()))
	writeJSON(w, 200, map[string]any{"ok": true, "logged_in": true, "username": cfg.Username})
}

func isValidAuthUsername(u string) bool {
	if len(u) == 0 || len(u) > 64 {
		return false
	}
	for i := 0; i < len(u); i++ {
		c := u[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '.' || c == '_' || c == '-' || c == '@'
		if !ok {
			return false
		}
	}
	return true
}

func handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	// Rotate session secret on authenticated logout to revoke outstanding tokens server-side
	authMu.Lock()
	cfg := loadAuthConfigLocked()
	if cfg.Enabled && isRequestAuthenticated(r, cfg) {
		cfg.SessionSecret = randomHex(32)
		if err := saveAuthConfigLocked(cfg); err != nil {
			authMu.Unlock()
			writeJSON(w, 500, map[string]any{"ok": false, "error": "吊销会话失败: " + err.Error()})
			return
		}
	}
	authMu.Unlock()
	setSessionCookie(w, r, "", -1)
	writeJSON(w, 200, map[string]any{"ok": true})
}

func handleAuthSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		Username       string `json:"username"`
		OldPassword    string `json:"old_password"`
		Password       string `json:"password"`
		RootPassword   string `json:"root_password"`
		BootstrapToken string `json:"bootstrap_token"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "invalid json"})
		return
	}
	if len(body.Password) < minAuthPassword {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "密码长度至少 8 位"})
		return
	}
	ip := clientRemoteIP(r)
	authMu.Lock()
	defer authMu.Unlock()
	if !checkAuthRateLimitLocked(ip) {
		writeAuthRateLimited(w, authRetryAfterSecondsLocked(ip), "失败次数过多，请稍后再试")
		return
	}
	missing := isAuthFileMissingLocked()
	cfg := loadAuthConfigLocked()
	usedBootstrap := false
	if missing {
		expected := ensureBootstrapTokenLocked()
		got := strings.TrimSpace(body.BootstrapToken)
		if got == "" || subtle.ConstantTimeCompare([]byte(got), []byte(expected)) != 1 {
			recordAuthFailureLocked(ip)
			writeJSON(w, http.StatusForbidden, map[string]any{
				"ok":             false,
				"error":          "首次初始化需要提供有效引导码（请在本机查看 /etc/mam/.bootstrap-token，或在启动前设置 >=12 位的 MAM_BOOTSTRAP_TOKEN 环境变量）",
				"setup_required": true,
			})
			return
		}
		usedBootstrap = true
	} else if cfg.Enabled {
		if !isRequestAuthenticated(r, cfg) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录后再修改密码"})
			return
		}
		if body.OldPassword == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "修改密码必须提供原密码"})
			return
		}
		if !verifyPanelPassword(cfg, body.OldPassword) {
			recordAuthFailureLocked(ip)
			writeJSON(w, 400, map[string]any{"ok": false, "error": "原密码不正确"})
			return
		}
		// 原密码+引导码同给时也消费引导码，杜绝留待复用。
		if bootstrapTokenMatchesLocked(body.BootstrapToken) {
			usedBootstrap = true
		}
	} else {
		// 即使面板鉴权当前处于关闭状态，重新启用/修改管理员密码也必须校验原密码或已存在的引导码，
		// 且绝不因未认证请求自动创建新引导码。
		verified := false
		if cfg.PasswordHash != "" && body.OldPassword != "" && verifyPanelPassword(cfg, body.OldPassword) {
			verified = true
		}
		// 即使原密码已验证，引导码同给也必须消费（一次性）。
		if bootstrapTokenMatchesLocked(body.BootstrapToken) {
			verified = true
			usedBootstrap = true
		}
		if !verified {
			recordAuthFailureLocked(ip)
			writeJSON(w, http.StatusForbidden, map[string]any{
				"ok":    false,
				"error": "重新设置管理员密码必须提供原密码（或本机已有的引导码）",
			})
			return
		}
	}
	u := strings.TrimSpace(body.Username)
	if u == "" {
		u = cfg.Username
		if u == "" {
			u = "admin"
		}
	}
	if !isValidAuthUsername(u) {
		writeJSON(w, 400, map[string]any{"ok": false, "error": "用户名仅支持英文字母、数字及 ._@- 字符，且不超过 64 位"})
		return
	}
	salt, hash, kdf, iterations := newPasswordCredentials(body.Password)
	secret := randomHex(32)
	cfg = panelAuthConfig{
		Enabled:       true,
		Username:      u,
		PasswordSalt:  salt,
		PasswordHash:  hash,
		SessionSecret: secret,
		KDF:           kdf,
		KDFIterations: iterations,
	}
	// 首启引导：OpenWrt 主路由上同步设置 root（SSH）密码，杜绝空口令
	// SSH。root_password 留空时首次设置默认与面板密码相同；改密时留空
	// 表示不改 root。设置失败则整体中止（面板密码也不落盘），可重试。
	rootApplied := false
	rootPW := body.RootPassword
	if rootPW == "" && missing {
		rootPW = body.Password
	}
	if rootPW != "" {
		applied, rerr := setRouterRootPassword(rootPW)
		if rerr != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": rerr.Error()})
			return
		}
		rootApplied = applied
	}
	if err := saveAuthConfigLocked(cfg); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	delete(authFails, ip)
	if missing || usedBootstrap {
		consumeBootstrapTokenLocked()
	}
	exp := time.Now().Add(authSessionTTL).Unix()
	tok := signSessionToken(cfg.Username, cfg.SessionSecret, exp)
	setSessionCookie(w, r, tok, int(authSessionTTL.Seconds()))
	writeJSON(w, 200, map[string]any{"ok": true, "enabled": true, "username": cfg.Username,
		"root_password_applied": rootApplied, "root_password_set": rootPasswordSet()})
}

func handleAuthDisable(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var body struct {
		OldPassword string `json:"old_password"`
		Password    string `json:"password"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16*1024)
	_ = json.NewDecoder(r.Body).Decode(&body)
	ip := clientRemoteIP(r)
	authMu.Lock()
	defer authMu.Unlock()
	if !checkAuthRateLimitLocked(ip) {
		writeAuthRateLimited(w, authRetryAfterSecondsLocked(ip), "失败次数过多，请稍后再试")
		return
	}
	if isAuthFileMissingLocked() {
		writeJSON(w, http.StatusForbidden, map[string]any{
			"ok":             false,
			"error":          "尚未初始化管理员密码，禁止在未初始化状态下关闭鉴权",
			"setup_required": true,
		})
		return
	}
	cfg := loadAuthConfigLocked()
	if cfg.Enabled {
		if !isRequestAuthenticated(r, cfg) {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"ok": false, "error": "请先登录后再关闭鉴权"})
			return
		}
		pw := body.OldPassword
		if pw == "" {
			pw = body.Password
		}
		if pw == "" {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "关闭鉴权必须提供当前管理员密码"})
			return
		}
		if !verifyPanelPassword(cfg, pw) {
			recordAuthFailureLocked(ip)
			writeJSON(w, 400, map[string]any{"ok": false, "error": "当前管理员密码不正确"})
			return
		}
	}
	cfg.Enabled = false
	cfg.SessionSecret = randomHex(32)
	if err := saveAuthConfigLocked(cfg); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	delete(authFails, ip)
	setSessionCookie(w, r, "", -1)
	writeJSON(w, 200, map[string]any{"ok": true, "enabled": false})
}
