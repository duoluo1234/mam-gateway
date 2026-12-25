package main

import "net/http"

const isPublicEdition = true

type ROSDeviceInfo struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	Name     string `json:"name"`
	HostName string `json:"host_name"`
	Comment  string `json:"comment"`
	Status   string `json:"status"`
	Online   bool   `json:"online"`
	Blocked  bool   `json:"blocked"`
}

func getROSDevicesCached(force bool) (map[string]ROSDeviceInfo, map[string]bool, bool) {
	return map[string]ROSDeviceInfo{}, map[string]bool{}, false
}

func handleROSDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "available": false, "devices": map[string]ROSDeviceInfo{}, "count": 0})
}

func handleROSWans(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "available": false, "wans": []any{}})
}

func handleROSHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"ok": true, "available": false, "checks": []any{}, "ports": []any{}})
}

func handleROSNATSync(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 404, map[string]any{"ok": false, "error": "当前为通用发行版，不包含路由器联动写入功能"})
}

func handleROSClientBlock(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 404, map[string]any{"ok": false, "error": "当前为通用发行版，不包含路由器联动写入功能"})
}

func friendlyWANLabel(iface string) string {
	return iface
}
