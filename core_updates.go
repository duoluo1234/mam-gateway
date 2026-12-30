package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const mamGitHubRepo = "duoluo1234/mam-gateway"

type CoreUpdateItem struct {
	Current     string `json:"current"`
	Latest      string `json:"latest"`
	HasUpdate   bool   `json:"has_update"`
	DownloadURL string `json:"download_url,omitempty"`
	ReleaseURL  string `json:"release_url,omitempty"`
}

type CoreUpdatesSummary struct {
	MosDNS    CoreUpdateItem `json:"mosdns"`
	Mihomo    CoreUpdateItem `json:"mihomo"`
	SingBox   CoreUpdateItem `json:"singbox"`
	Panel     CoreUpdateItem `json:"panel"`
	CheckedAt int64          `json:"checked_at"`
}

var semverRe = regexp.MustCompile(`v?(\d+)\.(\d+)\.(\d+)`)

// parseSemver3 extracts the first X.Y.Z semantic version tuple from strings like
// "v5.3.4-0-gb732318", "Mihomo Meta v1.19.35 linux amd64", or "v1.14.9".
func parseSemver3(raw string) ([3]int, string, bool) {
	m := semverRe.FindStringSubmatch(strings.TrimSpace(raw))
	if len(m) != 4 {
		return [3]int{}, "", false
	}
	a, err1 := strconv.Atoi(m[1])
	b, err2 := strconv.Atoi(m[2])
	c, err3 := strconv.Atoi(m[3])
	if err1 != nil || err2 != nil || err3 != nil {
		return [3]int{}, "", false
	}
	return [3]int{a, b, c}, "v" + m[1] + "." + m[2] + "." + m[3], true
}

func compareCoreVersion(currentRaw, latestTag string) (curClean string, latClean string, hasUpdate bool) {
	cv, cs, cok := parseSemver3(currentRaw)
	lv, ls, lok := parseSemver3(latestTag)
	if cok {
		curClean = cs
	} else {
		curClean = strings.TrimSpace(currentRaw)
	}
	if lok {
		latClean = ls
	} else {
		latClean = strings.TrimSpace(latestTag)
	}
	if !cok || !lok {
		return curClean, latClean, false
	}
	for i := 0; i < 3; i++ {
		if lv[i] > cv[i] {
			return curClean, latClean, true
		}
		if lv[i] < cv[i] {
			return curClean, latClean, false
		}
	}
	return curClean, latClean, false
}

var coreUpdateCache = struct {
	mu          sync.Mutex
	mosLatest   string
	mihLatest   string
	sbLatest    string
	panelLatest string
	checkedAt   time.Time
	checking    bool
}{}

func fetchLatestGitHubTag(repo string) string {
	b, err := ghGetJSON("https://api.github.com/repos/" + repo + "/releases/latest")
	if err != nil {
		return ""
	}
	var r struct {
		TagName string `json:"tag_name"`
	}
	if json.Unmarshal(b, &r) == nil {
		return strings.TrimSpace(r.TagName)
	}
	return ""
}

func refreshCoreUpdatesNow() {
	coreUpdateCache.mu.Lock()
	if coreUpdateCache.checking {
		coreUpdateCache.mu.Unlock()
		return
	}
	coreUpdateCache.checking = true
	coreUpdateCache.mu.Unlock()

	defer func() {
		coreUpdateCache.mu.Lock()
		coreUpdateCache.checking = false
		coreUpdateCache.mu.Unlock()
	}()

	var wg sync.WaitGroup
	var mosTag, mihTag, sbTag, panelTag string
	wg.Add(4)
	go func() {
		defer wg.Done()
		mosTag = fetchLatestGitHubTag("IrineSistiana/mosdns")
	}()
	go func() {
		defer wg.Done()
		if st, _, _, err := fetchMihomoReleases(false); err == nil && st != nil && st.Tag != "" {
			mihTag = st.Tag
		} else {
			mihTag = fetchLatestGitHubTag("MetaCubeX/mihomo")
		}
	}()
	go func() {
		defer wg.Done()
		if st, _, _, _, _, err := fetchSingBoxReleases(false); err == nil && st != nil && st.Tag != "" {
			sbTag = st.Tag
		} else {
			sbTag = fetchLatestGitHubTag("SagerNet/sing-box")
		}
	}()
	go func() {
		defer wg.Done()
		panelTag = fetchLatestGitHubTag(mamGitHubRepo)
	}()
	wg.Wait()

	coreUpdateCache.mu.Lock()
	if mosTag != "" {
		coreUpdateCache.mosLatest = mosTag
	}
	if mihTag != "" {
		coreUpdateCache.mihLatest = mihTag
	}
	if sbTag != "" {
		coreUpdateCache.sbLatest = sbTag
	}
	if panelTag != "" {
		coreUpdateCache.panelLatest = panelTag
	}
	if mosTag != "" || mihTag != "" || sbTag != "" || panelTag != "" {
		coreUpdateCache.checkedAt = time.Now()
	}
	coreUpdateCache.mu.Unlock()
}

func startCoreUpdateChecker() {
	go func() {
		time.Sleep(4 * time.Second)
		refreshCoreUpdatesNow()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			refreshCoreUpdatesNow()
		}
	}()
}

func buildPanelUpdateItem() CoreUpdateItem {
	coreUpdateCache.mu.Lock()
	pLat := coreUpdateCache.panelLatest
	chk := coreUpdateCache.checkedAt
	needBg := !coreUpdateCache.checking && (chk.IsZero() || time.Since(chk) > 6*time.Hour)
	coreUpdateCache.mu.Unlock()
	if needBg {
		go refreshCoreUpdatesNow()
	}
	pc, pl, pup := compareCoreVersion(panelVersion, pLat)
	item := CoreUpdateItem{Current: pc, Latest: pl, HasUpdate: pup}
	if pl != "" {
		arch := runtime.GOARCH
		if arch != "amd64" && arch != "arm64" {
			arch = "amd64"
		}
		item.DownloadURL = fmt.Sprintf("https://github.com/%s/releases/download/%s/mam-gateway-%s-linux-%s.tar.gz", mamGitHubRepo, pl, pl, arch)
		item.ReleaseURL = fmt.Sprintf("https://github.com/%s/releases/tag/%s", mamGitHubRepo, pl)
	}
	return item
}

func buildCoreUpdatesSummary(mosCur, mihCur, sbCur string) CoreUpdatesSummary {
	coreUpdateCache.mu.Lock()
	mosLat := coreUpdateCache.mosLatest
	mihLat := coreUpdateCache.mihLatest
	sbLat := coreUpdateCache.sbLatest
	chk := coreUpdateCache.checkedAt
	needBg := !coreUpdateCache.checking && (chk.IsZero() || time.Since(chk) > 6*time.Hour)
	coreUpdateCache.mu.Unlock()

	if needBg {
		go refreshCoreUpdatesNow()
	}

	mc, ml, mup := compareCoreVersion(mosCur, mosLat)
	hc, hl, hup := compareCoreVersion(mihCur, mihLat)
	sc, sl, sup := compareCoreVersion(sbCur, sbLat)
	// reF1nd 是独立平行增强分支，不拿官方版版本号对其误报「有新版」
	if strings.Contains(strings.ToLower(sbCur), "ref1nd") {
		sup = false
	}
	pItem := buildPanelUpdateItem()

	var ts int64
	if !chk.IsZero() {
		ts = chk.Unix()
	}
	return CoreUpdatesSummary{
		MosDNS:    CoreUpdateItem{Current: mc, Latest: ml, HasUpdate: mup},
		Mihomo:    CoreUpdateItem{Current: hc, Latest: hl, HasUpdate: hup},
		SingBox:   CoreUpdateItem{Current: sc, Latest: sl, HasUpdate: sup},
		Panel:     pItem,
		CheckedAt: ts,
	}
}

func handleCoreUpdatesCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		refreshCoreUpdatesNow()
	}
	bk := getBackendInfo()
	mosVer := readMosDNSVersionCached()
	writeJSON(w, 200, map[string]any{
		"ok":      true,
		"updates": buildCoreUpdatesSummary(mosVer, bk.MihomoVer, bk.SingVer),
	})
}
