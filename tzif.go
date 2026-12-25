package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ============================================================================
// RFC 9636 TZif (v1/v2/v3/v4 + Slim TZif) 二进制与 POSIX TZ Footer 解析引擎
// 支持任意未来年份（含 Slim TZif 末次跃迁后）的夏令时 / 冬季标准偏移精准计算
// ============================================================================

type tzifType struct {
	utOff int32
	isDST bool
	abbr  string
}

type tzifTransition struct {
	when int64
	idx  uint8
}

type tzifFile struct {
	Version     byte // 0='1', '2', '3', '4'
	Transitions []tzifTransition
	Types       []tzifType
	POSIXFooter string
	IsSlim      bool
}

type posixDateRule struct {
	kind  byte // 'M', 'J', 'n'
	month int
	week  int
	day   int
	sec   int // 当日秒偏移，可为负或 >= 86400（RFC 9636 扩展时间）
}

type posixTZRule struct {
	stdAbbr   string
	stdOffset int // ISO 秒偏移（东为正，如 UTC+8 = +28800, EST = -18000）
	hasDST    bool
	dstAbbr   string
	dstOffset int
	start     posixDateRule
	end       posixDateRule
}

type TimezoneInspectResult struct {
	OK             bool   `json:"ok"`
	Timezone       string `json:"timezone"`
	ZoneFile       string `json:"zone_file,omitempty"`
	TZifVersion    string `json:"tzif_version"`
	Format         string `json:"format"`
	TransitionCnt  int    `json:"transition_count"`
	POSIXFooter    string `json:"posix_footer"`
	EvaluatedAt    string `json:"evaluated_at"`
	CurrentAbbr    string `json:"current_abbr"`
	CurrentOffset  string `json:"current_offset"`
	CurrentOffSec  int    `json:"current_offset_sec"`
	IsDST          bool   `json:"is_dst"`
	HasDST         bool   `json:"has_dst"`
	WinterAbbr     string `json:"winter_abbr"`
	WinterOffset   string `json:"winter_offset"`
	WinterOffSec   int    `json:"winter_offset_sec"`
	SummerAbbr     string `json:"summer_abbr,omitempty"`
	SummerOffset   string `json:"summer_offset,omitempty"`
	SummerOffSec   int    `json:"summer_offset_sec,omitempty"`
	NextTransition string `json:"next_transition,omitempty"`
	LocalTime      string `json:"local_time"`
}

func formatUTCOffset(sec int) string {
	sign := "+"
	if sec < 0 {
		sign = "-"
		sec = -sec
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if s != 0 {
		return fmt.Sprintf("UTC%s%02d:%02d:%02d", sign, h, m, s)
	}
	return fmt.Sprintf("UTC%s%02d:%02d", sign, h, m)
}

// parseTZif 解析 RFC 9636 TZif v1/v2/v3/v4 二进制数据（自动优先解析 64-bit 数据块与 POSIX Footer）
func parseTZif(data []byte) (*tzifFile, error) {
	if len(data) < 44 || !bytes.Equal(data[:4], []byte("TZif")) {
		return nil, fmt.Errorf("无效 TZif 魔数")
	}
	ver := data[4]

	readBlock := func(off int, is64 bool) (*tzifFile, int, error) {
		if off+44 > len(data) || !bytes.Equal(data[off:off+4], []byte("TZif")) {
			return nil, off, fmt.Errorf("TZif 块头越界或无效")
		}
		v := data[off+4]
		isutcnt := int(binary.BigEndian.Uint32(data[off+20 : off+24]))
		isstdcnt := int(binary.BigEndian.Uint32(data[off+24 : off+28]))
		leapcnt := int(binary.BigEndian.Uint32(data[off+28 : off+32]))
		timecnt := int(binary.BigEndian.Uint32(data[off+32 : off+36]))
		typecnt := int(binary.BigEndian.Uint32(data[off+36 : off+40]))
		charcnt := int(binary.BigEndian.Uint32(data[off+40 : off+44]))

		cur := off + 44
		timeSize := 4
		leapSize := 8
		if is64 {
			timeSize = 8
			leapSize = 12
		}
		need := timecnt*timeSize + timecnt + typecnt*6 + charcnt + leapcnt*leapSize + isstdcnt + isutcnt
		if cur+need > len(data) {
			return nil, cur, fmt.Errorf("TZif 数据块截断")
		}

		trans := make([]tzifTransition, timecnt)
		for i := 0; i < timecnt; i++ {
			if is64 {
				trans[i].when = int64(binary.BigEndian.Uint64(data[cur : cur+8]))
			} else {
				trans[i].when = int64(int32(binary.BigEndian.Uint32(data[cur : cur+4])))
			}
			cur += timeSize
		}
		for i := 0; i < timecnt; i++ {
			trans[i].idx = data[cur]
			cur++
		}

		rawTypes := make([]struct {
			utOff   int32
			isDST   bool
			abbrIdx uint8
		}, typecnt)
		for i := 0; i < typecnt; i++ {
			rawTypes[i].utOff = int32(binary.BigEndian.Uint32(data[cur : cur+4]))
			rawTypes[i].isDST = data[cur+4] != 0
			rawTypes[i].abbrIdx = data[cur+5]
			cur += 6
		}
		abbrBytes := data[cur : cur+charcnt]
		cur += charcnt
		cur += leapcnt*leapSize + isstdcnt + isutcnt

		types := make([]tzifType, typecnt)
		for i, rt := range rawTypes {
			abbr := ""
			if int(rt.abbrIdx) < len(abbrBytes) {
				end := bytes.IndexByte(abbrBytes[rt.abbrIdx:], 0)
				if end >= 0 {
					abbr = string(abbrBytes[rt.abbrIdx : int(rt.abbrIdx)+end])
				} else {
					abbr = string(abbrBytes[rt.abbrIdx:])
				}
			}
			types[i] = tzifType{utOff: rt.utOff, isDST: rt.isDST, abbr: abbr}
		}
		return &tzifFile{Version: v, Transitions: trans, Types: types}, cur, nil
	}

	b1, nextOff, err := readBlock(0, false)
	if err != nil {
		return nil, err
	}
	if ver == 0 {
		return b1, nil
	}

	b2, footerOff, err := readBlock(nextOff, true)
	if err != nil {
		return nil, err
	}
	// RFC 9636 footer: \n<TZ string>\n
	if footerOff < len(data) {
		rest := data[footerOff:]
		if len(rest) >= 2 && rest[0] == '\n' {
			if end := bytes.IndexByte(rest[1:], '\n'); end >= 0 {
				b2.POSIXFooter = strings.TrimSpace(string(rest[1 : 1+end]))
			}
		}
	}
	// 判定 Slim TZif：有 POSIX footer 且末次显式跃迁早于 2035 年（或跃迁表为空）
	if b2.POSIXFooter != "" {
		if len(b2.Transitions) == 0 || b2.Transitions[len(b2.Transitions)-1].when < time.Date(2035, 1, 1, 0, 0, 0, 0, time.UTC).Unix() {
			b2.IsSlim = true
		}
	}
	return b2, nil
}

// parsePOSIXAbbr 解析时区缩写（支持字母形式如 EST 和尖括号引用如 <-03> / <+08>）
func parsePOSIXAbbr(s string) (string, string, error) {
	if s == "" {
		return "", "", fmt.Errorf("空缩写")
	}
	if s[0] == '<' {
		end := strings.IndexByte(s, '>')
		if end < 2 {
			return "", "", fmt.Errorf("无效尖括号缩写")
		}
		return s[1:end], s[end+1:], nil
	}
	i := 0
	for i < len(s) && ((s[i] >= 'A' && s[i] <= 'Z') || (s[i] >= 'a' && s[i] <= 'z')) {
		i++
	}
	if i == 0 {
		return "", "", fmt.Errorf("缺少时区缩写")
	}
	return s[:i], s[i:], nil
}

// parsePOSIXOffset 解析 [+|-]hh[:mm[:ss]]，返回秒数（保留 POSIX 原始符号，调用方按需取反）
func parsePOSIXOffset(s string) (int, string, error) {
	if s == "" {
		return 0, "", fmt.Errorf("空偏移")
	}
	sign := 1
	i := 0
	if s[0] == '+' {
		i++
	} else if s[0] == '-' {
		sign = -1
		i++
	}
	start := i
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == ':') {
		i++
	}
	tok := s[start:i]
	if tok == "" {
		return 0, "", fmt.Errorf("缺少偏移数字")
	}
	parts := strings.Split(tok, ":")
	if len(parts) > 3 {
		return 0, "", fmt.Errorf("无效偏移格式: %s", tok)
	}
	h, err := strconv.Atoi(parts[0])
	if err != nil {
		return 0, "", err
	}
	m, sec := 0, 0
	if len(parts) >= 2 {
		if m, err = strconv.Atoi(parts[1]); err != nil {
			return 0, "", err
		}
	}
	if len(parts) == 3 {
		if sec, err = strconv.Atoi(parts[2]); err != nil {
			return 0, "", err
		}
	}
	return sign * (h*3600 + m*60 + sec), s[i:], nil
}

func parsePOSIXDateRule(s string) (posixDateRule, error) {
	r := posixDateRule{sec: 2 * 3600} // RFC 9636 默认切换时间 02:00:00
	datePart := s
	if slash := strings.IndexByte(s, '/'); slash >= 0 {
		datePart = s[:slash]
		tSec, rem, err := parsePOSIXOffset(s[slash+1:])
		if err != nil || rem != "" {
			return r, fmt.Errorf("无效切换时间: %s", s)
		}
		r.sec = tSec
	}
	if strings.HasPrefix(datePart, "M") {
		parts := strings.Split(datePart[1:], ".")
		if len(parts) != 3 {
			return r, fmt.Errorf("无效 M 规则: %s", datePart)
		}
		m, e1 := strconv.Atoi(parts[0])
		w, e2 := strconv.Atoi(parts[1])
		d, e3 := strconv.Atoi(parts[2])
		if e1 != nil || e2 != nil || e3 != nil || m < 1 || m > 12 || w < 1 || w > 5 || d < 0 || d > 6 {
			return r, fmt.Errorf("M 规则越界: %s", datePart)
		}
		r.kind, r.month, r.week, r.day = 'M', m, w, d
		return r, nil
	}
	if strings.HasPrefix(datePart, "J") {
		d, err := strconv.Atoi(datePart[1:])
		if err != nil || d < 1 || d > 365 {
			return r, fmt.Errorf("无效 J 规则: %s", datePart)
		}
		r.kind, r.day = 'J', d
		return r, nil
	}
	d, err := strconv.Atoi(datePart)
	if err != nil || d < 0 || d > 365 {
		return r, fmt.Errorf("无效 Julian 日规则: %s", datePart)
	}
	r.kind, r.day = 'n', d
	return r, nil
}

func parsePOSIXTZ(tz string) (*posixTZRule, error) {
	tz = strings.TrimSpace(tz)
	if tz == "" {
		return nil, fmt.Errorf("空 POSIX TZ")
	}
	stdAbbr, rest, err := parsePOSIXAbbr(tz)
	if err != nil {
		return nil, err
	}
	posixOff, rest, err := parsePOSIXOffset(rest)
	if err != nil {
		return nil, err
	}
	rule := &posixTZRule{
		stdAbbr:   stdAbbr,
		stdOffset: -posixOff, // POSIX 与 ISO 符号相反
	}
	if rest == "" {
		return rule, nil
	}
	// 解析 DST 段
	dstAbbr, rest, err := parsePOSIXAbbr(rest)
	if err != nil {
		return nil, err
	}
	rule.hasDST = true
	rule.dstAbbr = dstAbbr
	rule.dstOffset = rule.stdOffset + 3600 // 默认比标准时间快 1 小时
	if rest != "" && rest[0] != ',' {
		dstPosixOff, r2, err := parsePOSIXOffset(rest)
		if err != nil {
			return nil, err
		}
		rule.dstOffset = -dstPosixOff
		rest = r2
	}
	if strings.HasPrefix(rest, ",") {
		parts := strings.Split(rest[1:], ",")
		if len(parts) != 2 {
			return nil, fmt.Errorf("无效 DST 规则: %s", rest)
		}
		if rule.start, err = parsePOSIXDateRule(parts[0]); err != nil {
			return nil, err
		}
		if rule.end, err = parsePOSIXDateRule(parts[1]); err != nil {
			return nil, err
		}
	}
	return rule, nil
}

func isLeapYear(y int) bool {
	return (y%4 == 0 && y%100 != 0) || y%400 == 0
}

// evalDateRuleUnix 计算指定年份下某条 POSIX 规则对应的 UTC Unix 时间戳
func evalDateRuleUnix(year int, r posixDateRule, baseOffsetSec int) int64 {
	var t time.Time
	switch r.kind {
	case 'M':
		// 计算该月第 w 周的星期 d（w=5 表示最后一个星期 d）
		first := time.Date(year, time.Month(r.month), 1, 0, 0, 0, 0, time.UTC)
		firstWD := int(first.Weekday())
		delta := (r.day - firstWD + 7) % 7
		day := 1 + delta + (r.week-1)*7
		daysInMonth := time.Date(year, time.Month(r.month)+1, 0, 0, 0, 0, 0, time.UTC).Day()
		if day > daysInMonth {
			day -= 7
		}
		t = time.Date(year, time.Month(r.month), day, 0, 0, 0, 0, time.UTC)
	case 'J':
		// 1..365，不计闰日（2月29日跳过）
		d := r.day
		if isLeapYear(year) && d >= 60 {
			d++
		}
		t = time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d-1)
	default:
		// 0..365，计闰日
		t = time.Date(year, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, r.day)
	}
	return t.Unix() + int64(r.sec) - int64(baseOffsetSec)
}

func (f *tzifFile) lookupAt(ts int64) (abbr string, offSec int, isDST bool, nextTrans int64) {
	// 1. 若在显式跃迁表范围内，直接二分查表
	n := len(f.Transitions)
	if n > 0 && ts < f.Transitions[n-1].when {
		lo, hi := 0, n-1
		for lo < hi {
			mid := (lo + hi + 1) / 2
			if f.Transitions[mid].when <= ts {
				lo = mid
			} else {
				hi = mid - 1
			}
		}
		if ts < f.Transitions[0].when {
			if len(f.Types) > 0 {
				t0 := f.Types[0]
				return t0.abbr, int(t0.utOff), t0.isDST, f.Transitions[0].when
			}
		} else {
			tt := f.Types[f.Transitions[lo].idx]
			var next int64
			if lo+1 < n {
				next = f.Transitions[lo+1].when
			}
			return tt.abbr, int(tt.utOff), tt.isDST, next
		}
	}

	// 2. 超出末次显式跃迁（Slim TZif 核心路径）：按 RFC 9636 POSIX TZ Footer 推算
	if rule, err := parsePOSIXTZ(f.POSIXFooter); err == nil {
		if !rule.hasDST {
			return rule.stdAbbr, rule.stdOffset, false, 0
		}
		year := time.Unix(ts, 0).UTC().Year()
		startTS := evalDateRuleUnix(year, rule.start, rule.stdOffset)
		endTS := evalDateRuleUnix(year, rule.end, rule.dstOffset)
		if startTS < endTS {
			// 北半球：startTS <= ts < endTS 为夏令时，其余为冬季标准时间
			if ts >= startTS && ts < endTS {
				return rule.dstAbbr, rule.dstOffset, true, endTS
			}
			if ts < startTS {
				return rule.stdAbbr, rule.stdOffset, false, startTS
			}
			nextStart := evalDateRuleUnix(year+1, rule.start, rule.stdOffset)
			return rule.stdAbbr, rule.stdOffset, false, nextStart
		}
		// 南半球：跨年夏令时（ts >= startTS || ts < endTS 为夏令时，endTS <= ts < startTS 为冬季标准时间）
		if ts >= endTS && ts < startTS {
			return rule.stdAbbr, rule.stdOffset, false, startTS
		}
		if ts < endTS {
			return rule.dstAbbr, rule.dstOffset, true, endTS
		}
		nextEnd := evalDateRuleUnix(year+1, rule.end, rule.dstOffset)
		return rule.dstAbbr, rule.dstOffset, true, nextEnd
	}

	if n > 0 {
		tt := f.Types[f.Transitions[n-1].idx]
		return tt.abbr, int(tt.utOff), tt.isDST, 0
	}
	if len(f.Types) > 0 {
		tt := f.Types[0]
		return tt.abbr, int(tt.utOff), tt.isDST, 0
	}
	return "UTC", 0, false, 0
}

func detectSystemTimezone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" && !strings.HasPrefix(tz, ":") {
		return tz
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if s := strings.TrimSpace(string(b)); s != "" {
			return s
		}
	}
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		if idx := strings.Index(target, "zoneinfo/"); idx >= 0 {
			return strings.TrimPrefix(target[idx+len("zoneinfo/"):], "/")
		}
	}
	return "Asia/Shanghai"
}

var validTZNameRe = regexp.MustCompile(`^[A-Za-z0-9_+\-]+(/[A-Za-z0-9_+\-]+){0,2}$`)

func inspectTimezoneRFC9636(tzName string, evalTime time.Time) (*TimezoneInspectResult, error) {
	if tzName == "" {
		tzName = detectSystemTimezone()
	}
	if !validTZNameRe.MatchString(tzName) || strings.Contains(tzName, "..") {
		return nil, fmt.Errorf("非法的时区名称: %s", tzName)
	}
	candidates := []string{
		filepath.Join("/usr/share/zoneinfo", tzName),
		filepath.Join("/var/db/timezone/zoneinfo", tzName), // macOS 兼容
	}
	var zoneFile string
	var raw []byte
	var err error
	for _, p := range candidates {
		if raw, err = os.ReadFile(p); err == nil {
			zoneFile = p
			break
		}
	}
	if len(raw) == 0 {
		return nil, fmt.Errorf("未找到时区文件 %s", tzName)
	}

	zf, err := parseTZif(raw)
	if err != nil {
		return nil, err
	}

	ts := evalTime.Unix()
	abbr, offSec, isDST, nextTS := zf.lookupAt(ts)

	verStr := "v1"
	if zf.Version != 0 {
		verStr = fmt.Sprintf("v%c (RFC 9636)", zf.Version)
	}
	fmtStr := "Fat TZif"
	if zf.IsSlim {
		fmtStr = "Slim TZif (RFC 9636)"
	}

	res := &TimezoneInspectResult{
		OK:            true,
		Timezone:      tzName,
		ZoneFile:      zoneFile,
		TZifVersion:   verStr,
		Format:        fmtStr,
		TransitionCnt: len(zf.Transitions),
		POSIXFooter:   zf.POSIXFooter,
		EvaluatedAt:   evalTime.UTC().Format(time.RFC3339),
		CurrentAbbr:   abbr,
		CurrentOffset: formatUTCOffset(offSec),
		CurrentOffSec: offSec,
		IsDST:         isDST,
		WinterAbbr:    abbr,
		WinterOffset:  formatUTCOffset(offSec),
		WinterOffSec:  offSec,
		LocalTime:     evalTime.In(time.FixedZone(abbr, offSec)).Format("2006-01-02 15:04:05 MST"),
	}

	// 精准提取夏令时区的冬季标准偏移与夏季夏令时偏移
	if rule, err := parsePOSIXTZ(zf.POSIXFooter); err == nil {
		res.HasDST = rule.hasDST
		res.WinterAbbr = rule.stdAbbr
		res.WinterOffset = formatUTCOffset(rule.stdOffset)
		res.WinterOffSec = rule.stdOffset
		if rule.hasDST {
			res.SummerAbbr = rule.dstAbbr
			res.SummerOffset = formatUTCOffset(rule.dstOffset)
			res.SummerOffSec = rule.dstOffset
		}
	}
	if nextTS > 0 {
		res.NextTransition = time.Unix(nextTS, 0).UTC().Format(time.RFC3339)
	}
	return res, nil
}

// ==================== HTTP Handler ====================

func handleSystemTimezone(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		tz := strings.TrimSpace(r.URL.Query().Get("tz"))
		evalTime := time.Now()
		if atStr := strings.TrimSpace(r.URL.Query().Get("at")); atStr != "" {
			if parsed, err := time.Parse(time.RFC3339, atStr); err == nil {
				evalTime = parsed
			}
		}
		res, err := inspectTimezoneRFC9636(tz, evalTime)
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, 200, res)
		return
	}
	if r.Method == http.MethodPost {
		var req struct {
			Timezone string `json:"timezone"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req); err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		tz := strings.TrimSpace(req.Timezone)
		res, err := inspectTimezoneRFC9636(tz, time.Now())
		if err != nil {
			writeJSON(w, 400, map[string]any{"ok": false, "error": err.Error()})
			return
		}
		// 同步系统时区（仅在有权限的 Linux 网关上生效）
		if strings.HasPrefix(res.ZoneFile, "/usr/share/zoneinfo/") {
			_ = os.Remove("/etc/localtime")
			_ = os.Symlink(res.ZoneFile, "/etc/localtime")
			_ = os.WriteFile("/etc/timezone", []byte(tz+"\n"), 0o644)
			_ = os.Setenv("TZ", tz)
		}
		writeJSON(w, 200, map[string]any{
			"ok":      true,
			"message": fmt.Sprintf("网关时区已切换为 %s（%s · 冬季偏移 %s）", tz, res.CurrentOffset, res.WinterOffset),
			"info":    res,
		})
		return
	}
	writeJSON(w, 405, map[string]any{"ok": false, "error": "method not allowed"})
}
