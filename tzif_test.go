package main

import (
	"testing"
	"time"
)

func TestTZif_RFC9636_SlimAndWinterSummerOffsets(t *testing.T) {
	// 1. 亚洲无夏令时：Asia/Shanghai (CST-8)
	sh, err := inspectTimezoneRFC9636("Asia/Shanghai", time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Asia/Shanghai failed: %v", err)
	}
	if sh.CurrentOffSec != 8*3600 || sh.WinterOffSec != 8*3600 || sh.HasDST {
		t.Fatalf("Asia/Shanghai unexpected: %+v", sh)
	}

	// 2. 北半球夏令时：America/New_York 2050 年冬季 (EST UTC-5) vs 夏季 (EDT UTC-4) — 验证 Slim TZif 远期推算
	nyWinter, err := inspectTimezoneRFC9636("America/New_York", time.Date(2050, 1, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("NY winter failed: %v", err)
	}
	if nyWinter.IsDST || nyWinter.CurrentOffSec != -5*3600 || nyWinter.WinterOffSec != -5*3600 || nyWinter.SummerOffSec != -4*3600 {
		t.Fatalf("NY 2050 winter unexpected: %+v", nyWinter)
	}
	nySummer, err := inspectTimezoneRFC9636("America/New_York", time.Date(2050, 7, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("NY summer failed: %v", err)
	}
	if !nySummer.IsDST || nySummer.CurrentOffSec != -4*3600 || nySummer.WinterOffSec != -5*3600 {
		t.Fatalf("NY 2050 summer unexpected: %+v", nySummer)
	}

	// 3. 欧洲夏令时：Europe/Berlin 2050 年冬季 (CET UTC+1) vs 夏季 (CEST UTC+2)
	deWinter, err := inspectTimezoneRFC9636("Europe/Berlin", time.Date(2050, 12, 25, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Berlin winter failed: %v", err)
	}
	if deWinter.IsDST || deWinter.CurrentOffSec != 3600 || deWinter.WinterOffSec != 3600 || deWinter.SummerOffSec != 7200 {
		t.Fatalf("Berlin 2050 winter unexpected: %+v", deWinter)
	}

	// 4. 南半球跨年夏令时：Australia/Sydney 2050 年 7 月（南半球冬季 AEST UTC+10）vs 1 月（南半球夏季 AEDT UTC+11）
	auWinter, err := inspectTimezoneRFC9636("Australia/Sydney", time.Date(2050, 7, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Sydney winter failed: %v", err)
	}
	if auWinter.IsDST || auWinter.CurrentOffSec != 10*3600 || auWinter.WinterOffSec != 10*3600 || auWinter.SummerOffSec != 11*3600 {
		t.Fatalf("Sydney 2050 winter unexpected: %+v", auWinter)
	}
	auSummer, err := inspectTimezoneRFC9636("Australia/Sydney", time.Date(2050, 1, 15, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Sydney summer failed: %v", err)
	}
	if !auSummer.IsDST || auSummer.CurrentOffSec != 11*3600 {
		t.Fatalf("Sydney 2050 summer unexpected: %+v", auSummer)
	}
}
