package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ============================================================================
// 90天/365天长期流量与 DNS 趋势 + 85%→75% 水位自动分级清理 (Long-Term Analytics)
//   - 双层紧凑聚合: Hourly (默认保留 30 天) + Daily (保留 365 天，完整展示 90 天按日趋势)
//   - 存储预算水位自清理: 达到 85% 容量自动裁剪最旧小时明细直至回落 75%，永久保留日级核心总量
//   路由:
//     GET   /api/mam/analytics/longterm
//     PUT   /api/mam/analytics/config
//     POST  /api/mam/analytics/cleanup
// ============================================================================

const analyticsHistoryFile = "/var/lib/mam/analytics-history.json"

type AnalyticsHourBucket struct {
	HourUnix   int64  `json:"hour_unix"`   // 整点秒级时间戳
	UpBytes    uint64 `json:"up_bytes"`
	DownBytes  uint64 `json:"down_bytes"`
	DNSQueries int64  `json:"dns_queries"`
	PeakConns  int    `json:"peak_conns"`
}

type AnalyticsDayBucket struct {
	Date       string `json:"date"`        // "YYYY-MM-DD" (按本地系统时区划分)
	UpBytes    uint64 `json:"up_bytes"`
	DownBytes  uint64 `json:"down_bytes"`
	DNSQueries int64  `json:"dns_queries"`
	PeakConns  int    `json:"peak_conns"`
}

type AnalyticsStorageConfig struct {
	BudgetKB       int `json:"budget_kb"`        // 存储预算上限 (KB)，默认 4096 KB (4 MiB)
	HourlyKeepDays int `json:"hourly_keep_days"` // 小时明细保留天数，默认 30 天
	DailyKeepDays  int `json:"daily_keep_days"`  // 日趋势保留天数，默认 365 天 (支持 90 天与全年视图)
}

type AnalyticsHistoryStore struct {
	Config         AnalyticsStorageConfig `json:"config"`
	Hourly         []AnalyticsHourBucket  `json:"hourly"`
	Daily          []AnalyticsDayBucket   `json:"daily"`
	AutoCleanCount int                    `json:"auto_clean_count"`
	LastAutoClean  string                 `json:"last_auto_clean,omitempty"`
}

var (
	analyticsMu          sync.Mutex
	analyticsLoaded      bool
	analyticsStore       AnalyticsHistoryStore
	analyticsLastSampleT time.Time
	analyticsLastDNSTot  int64
	analyticsLastFlushT  time.Time
	analyticsDirty       bool
)

func defaultAnalyticsConfig() AnalyticsStorageConfig {
	return AnalyticsStorageConfig{
		BudgetKB:       4096,
		HourlyKeepDays: 30,
		DailyKeepDays:  365,
	}
}

func ensureAnalyticsLoadedLocked() {
	if analyticsLoaded {
		return
	}
	analyticsLoaded = true
	analyticsStore = AnalyticsHistoryStore{
		Config: defaultAnalyticsConfig(),
		Hourly: []AnalyticsHourBucket{},
		Daily:  []AnalyticsDayBucket{},
	}
	raw, err := os.ReadFile(analyticsHistoryFile)
	if err == nil {
		_ = json.Unmarshal(raw, &analyticsStore)
	}
	if analyticsStore.Config.BudgetKB < 128 {
		analyticsStore.Config.BudgetKB = 4096
	}
	if analyticsStore.Config.HourlyKeepDays <= 0 {
		analyticsStore.Config.HourlyKeepDays = 30
	}
	if analyticsStore.Config.DailyKeepDays < 90 {
		analyticsStore.Config.DailyKeepDays = 365
	}
	if analyticsStore.Hourly == nil {
		analyticsStore.Hourly = []AnalyticsHourBucket{}
	}
	if analyticsStore.Daily == nil {
		analyticsStore.Daily = []AnalyticsDayBucket{}
	}
}

func pruneAndFlushAnalyticsLocked(force bool) {
	if !analyticsDirty && !force {
		return
	}
	now := time.Now()
	hourCutoff := now.Add(-time.Duration(analyticsStore.Config.HourlyKeepDays) * 24 * time.Hour).Unix()
	dayCutoff := now.Add(-time.Duration(analyticsStore.Config.DailyKeepDays) * 24 * time.Hour).Format("2006-01-02")

	var nextHourly []AnalyticsHourBucket
	for _, h := range analyticsStore.Hourly {
		if h.HourUnix >= hourCutoff {
			nextHourly = append(nextHourly, h)
		}
	}
	analyticsStore.Hourly = nextHourly

	var nextDaily []AnalyticsDayBucket
	for _, d := range analyticsStore.Daily {
		if d.Date >= dayCutoff {
			nextDaily = append(nextDaily, d)
		}
	}
	analyticsStore.Daily = nextDaily

	b, err := json.Marshal(analyticsStore)
	if err != nil {
		return
	}

	// Watermark auto-tiering cleanup: trigger at 85% budget, trim oldest hourly buckets down to <= 75% budget
	budgetBytes := analyticsStore.Config.BudgetKB * 1024
	highWater := budgetBytes * 85 / 100
	lowWater := budgetBytes * 75 / 100
	if budgetBytes > 0 && len(b) >= highWater && len(analyticsStore.Hourly) > 24 {
		for len(b) > lowWater && len(analyticsStore.Hourly) > 24 {
			drop := len(analyticsStore.Hourly) / 5
			if drop < 12 {
				drop = 12
			}
			if len(analyticsStore.Hourly)-drop < 24 {
				drop = len(analyticsStore.Hourly) - 24
			}
			if drop <= 0 {
				break
			}
			analyticsStore.Hourly = analyticsStore.Hourly[drop:]
			b, _ = json.Marshal(analyticsStore)
		}
		analyticsStore.AutoCleanCount++
		analyticsStore.LastAutoClean = now.Format("2006-01-02 15:04:05")
		b, _ = json.Marshal(analyticsStore)
	}

	_ = os.MkdirAll(filepath.Dir(analyticsHistoryFile), 0o755)
	tmp := analyticsHistoryFile + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		_ = os.Rename(tmp, analyticsHistoryFile)
		analyticsDirty = false
		analyticsLastFlushT = now
	}
}

// recordLongTermAnalyticsSample is hooked into the 2-second traffic sampler (pure in-memory, flushes once per 60s).
func recordLongTermAnalyticsSample(snap TrafficBarSnapshot) {
	now := time.Now()
	dnsTotal := getMosDNSMetrics().QueryTotal

	analyticsMu.Lock()
	defer analyticsMu.Unlock()
	ensureAnalyticsLoadedLocked()

	dtSec := 2.0
	if !analyticsLastSampleT.IsZero() {
		d := now.Sub(analyticsLastSampleT).Seconds()
		if d > 0 && d <= 15 {
			dtSec = d
		}
	}
	analyticsLastSampleT = now

	upDelta := uint64(float64(snap.UpBps) * dtSec / 8.0)
	downDelta := uint64(float64(snap.DownBps) * dtSec / 8.0)
	var dnsDelta int64
	if analyticsLastDNSTot > 0 {
		if dnsTotal >= analyticsLastDNSTot {
			dnsDelta = dnsTotal - analyticsLastDNSTot
		} else if dnsTotal > 0 {
			// MosDNS restarted and counter reset to 0: count new queries immediately
			dnsDelta = dnsTotal
		}
	}
	if dnsTotal > 0 {
		analyticsLastDNSTot = dnsTotal
	}

	hourTs := (now.Unix() / 3600) * 3600
	nH := len(analyticsStore.Hourly)
	if nH > 0 && analyticsStore.Hourly[nH-1].HourUnix == hourTs {
		hb := &analyticsStore.Hourly[nH-1]
		hb.UpBytes += upDelta
		hb.DownBytes += downDelta
		hb.DNSQueries += dnsDelta
		if snap.ConnsTotal > hb.PeakConns {
			hb.PeakConns = snap.ConnsTotal
		}
	} else {
		analyticsStore.Hourly = append(analyticsStore.Hourly, AnalyticsHourBucket{
			HourUnix:   hourTs,
			UpBytes:    upDelta,
			DownBytes:  downDelta,
			DNSQueries: dnsDelta,
			PeakConns:  snap.ConnsTotal,
		})
	}

	dayKey := now.Format("2006-01-02")
	nD := len(analyticsStore.Daily)
	if nD > 0 && analyticsStore.Daily[nD-1].Date == dayKey {
		db := &analyticsStore.Daily[nD-1]
		db.UpBytes += upDelta
		db.DownBytes += downDelta
		db.DNSQueries += dnsDelta
		if snap.ConnsTotal > db.PeakConns {
			db.PeakConns = snap.ConnsTotal
		}
	} else {
		analyticsStore.Daily = append(analyticsStore.Daily, AnalyticsDayBucket{
			Date:       dayKey,
			UpBytes:    upDelta,
			DownBytes:  downDelta,
			DNSQueries: dnsDelta,
			PeakConns:  snap.ConnsTotal,
		})
	}

	analyticsDirty = true
	if analyticsLastFlushT.IsZero() || now.Sub(analyticsLastFlushT) >= 60*time.Second {
		pruneAndFlushAnalyticsLocked(false)
	}
}

func handleAnalyticsAPI(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case p == "/api/mam/analytics/longterm" && r.Method == http.MethodGet:
		daysParam := r.URL.Query().Get("days")
		limitDays := 90
		if daysParam == "30" {
			limitDays = 30
		} else if daysParam == "365" {
			limitDays = 365
		}

		analyticsMu.Lock()
		ensureAnalyticsLoadedLocked()
		pruneAndFlushAnalyticsLocked(false)
		cfg := analyticsStore.Config
		autoCnt := analyticsStore.AutoCleanCount
		lastClean := analyticsStore.LastAutoClean
		hourly := make([]AnalyticsHourBucket, len(analyticsStore.Hourly))
		copy(hourly, analyticsStore.Hourly)
		daily := make([]AnalyticsDayBucket, len(analyticsStore.Daily))
		copy(daily, analyticsStore.Daily)
		analyticsMu.Unlock()

		sort.Slice(daily, func(i, j int) bool { return daily[i].Date < daily[j].Date })
		if len(daily) > limitDays {
			daily = daily[len(daily)-limitDays:]
		}
		if len(hourly) > 168 { // Return last 7 days (168h) of hourly detail for fast chart switching
			hourly = hourly[len(hourly)-168:]
		}

		var fileBytes int64
		if fi, err := os.Stat(analyticsHistoryFile); err == nil {
			fileBytes = fi.Size()
		}
		var totalUp, totalDown uint64
		var totalDNS int64
		for _, d := range daily {
			totalUp += d.UpBytes
			totalDown += d.DownBytes
			totalDNS += d.DNSQueries
		}

		usagePct := 0.0
		if cfg.BudgetKB > 0 {
			usagePct = float64(fileBytes) * 100.0 / float64(cfg.BudgetKB*1024)
		}

		writeJSON(w, 200, map[string]any{
			"ok":               true,
			"config":           cfg,
			"storage_bytes":    fileBytes,
			"usage_pct":        float64(int(usagePct*10+0.5)) / 10.0,
			"auto_clean_count": autoCnt,
			"last_auto_clean":  lastClean,
			"total_up_bytes":   totalUp,
			"total_down_bytes": totalDown,
			"total_dns":        totalDNS,
			"daily":            daily,
			"hourly_7d":        hourly,
			"timezone":         time.Now().Location().String(),
		})

	case p == "/api/mam/analytics/config" && (r.Method == http.MethodPut || r.Method == http.MethodPost):
		var incoming AnalyticsStorageConfig
		if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&incoming); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": "JSON 无效"})
			return
		}
		if incoming.BudgetKB < 128 {
			incoming.BudgetKB = 128
		}
		if incoming.HourlyKeepDays < 1 {
			incoming.HourlyKeepDays = 7
		}
		if incoming.DailyKeepDays < 30 {
			incoming.DailyKeepDays = 90
		}
		analyticsMu.Lock()
		ensureAnalyticsLoadedLocked()
		analyticsStore.Config = incoming
		analyticsDirty = true
		pruneAndFlushAnalyticsLocked(true)
		analyticsMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true, "config": incoming})

	case p == "/api/mam/analytics/cleanup" && r.Method == http.MethodPost:
		var req struct {
			Scope string `json:"scope"` // "hourly" | "older_30d" | "all"
		}
		_ = json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req)
		analyticsMu.Lock()
		ensureAnalyticsLoadedLocked()
		switch req.Scope {
		case "hourly":
			analyticsStore.Hourly = []AnalyticsHourBucket{}
		case "older_30d":
			cut := time.Now().Add(-30 * 24 * time.Hour).Format("2006-01-02")
			var kept []AnalyticsDayBucket
			for _, d := range analyticsStore.Daily {
				if d.Date >= cut {
					kept = append(kept, d)
				}
			}
			analyticsStore.Daily = kept
			analyticsStore.Hourly = []AnalyticsHourBucket{}
		case "all":
			analyticsStore.Hourly = []AnalyticsHourBucket{}
			analyticsStore.Daily = []AnalyticsDayBucket{}
		default:
			analyticsStore.Hourly = []AnalyticsHourBucket{}
		}
		analyticsDirty = true
		pruneAndFlushAnalyticsLocked(true)
		analyticsMu.Unlock()
		writeJSON(w, 200, map[string]any{"ok": true})

	default:
		writeJSON(w, 404, map[string]any{"ok": false, "error": "unknown analytics endpoint"})
	}
}
