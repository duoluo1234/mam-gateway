package main

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const onboardingStateFile = "/etc/mam/onboarding.json"

type OnboardingState struct {
	Completed   bool   `json:"completed"`
	CompletedAt string `json:"completed_at,omitempty"`
	Skipped     bool   `json:"skipped,omitempty"`
}

func loadOnboardingState() OnboardingState {
	raw, err := os.ReadFile(onboardingStateFile)
	if err != nil {
		return OnboardingState{}
	}
	var st OnboardingState
	_ = json.Unmarshal(raw, &st)
	return st
}

func saveOnboardingState(st OnboardingState) error {
	if err := os.MkdirAll(filepath.Dir(onboardingStateFile), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	return atomicWriteFile(onboardingStateFile, append(b, '\n'), 0o600)
}

func handleOnboardingStatus(w http.ResponseWriter, r *http.Request) {
	st := loadOnboardingState()
	raCfg := loadRouterAdapterConfig()
	mosCfg := loadMosDNSConfig()
	bk := getBackendInfo()
	homePorts := collectHomeInboundPorts()

	authMu.Lock()
	authCfg := loadAuthConfigLocked()
	authMu.Unlock()

	// Check if providers exist (to avoid popping up forced wizard on already-configured production gateways)
	providerCount := 0
	if b, code, err := mihomoReq("GET", "/providers/proxies", nil); err == nil && code == 200 {
		var pr struct {
			Providers map[string]any `json:"providers"`
		}
		if json.Unmarshal(b, &pr) == nil {
			providerCount = len(pr.Providers)
		}
	}
	alreadyInUse := providerCount > 0 || raCfg.LastCheckAt != "" || len(homePorts) > 0
	needsWizard := !st.Completed && !st.Skipped && !alreadyInUse

	writeJSON(w, 200, map[string]any{
		"ok":             true,
		"completed":      st.Completed,
		"skipped":        st.Skipped,
		"needs_wizard":   needsWizard,
		"router_type":    raCfg.Type,
		"router_url":     raCfg.BaseURL,
		"router_ok":      raCfg.LastStatus != "",
		"gateway_ip":     raCfg.GatewayIP,
		"gateway_ipv6":   detectPrimaryIPv6ULA(),
		"provider_count": providerCount,
		"active_core":    bk.Active,
		"dns_mode":       mosCfg.Mode,
		"home_ports":     homePorts,
		"auth_enabled":   authCfg.Enabled,
	})
}

func handleOnboardingComplete(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]any{"ok": false, "error": "POST only"})
		return
	}
	var req struct {
		Skipped bool `json:"skipped"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	st := OnboardingState{
		Completed:   !req.Skipped,
		Skipped:     req.Skipped,
		CompletedAt: time.Now().Format("2006-01-02 15:04:05"),
	}
	if err := saveOnboardingState(st); err != nil {
		writeJSON(w, 500, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "state": st})
}
