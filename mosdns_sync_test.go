package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteSyncedMosDNSBlockAndRollback(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "direct_domains.txt")
	old := "manual.example\n# --- m@m-proxy-sync-start ---\ndomain:old.example\n# --- m@m-proxy-sync-end ---\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	changed, oldBytes, err := writeSyncedMosDNSBlock(path, []string{"example.com", "+.foo.example", "bad newline\nexample.org"})
	if err != nil {
		t.Fatal(err)
	}
	if !changed || string(oldBytes) != old {
		t.Fatalf("changed=%v old=%q", changed, oldBytes)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(got)
	if !strings.Contains(text, "manual.example") || !strings.Contains(text, "domain:example.com") ||
		!strings.Contains(text, "domain:foo.example") {
		t.Fatalf("unexpected new content: %q", text)
	}
	if strings.Contains(text, "old.example") {
		t.Fatalf("old synced rule was not removed: %q", text)
	}
	if err := restoreMosDNSFile(path, oldBytes); err != nil {
		t.Fatal(err)
	}
	got, _ = os.ReadFile(path)
	if string(got) != old {
		t.Fatalf("rollback content mismatch: %q", got)
	}

	missing := filepath.Join(dir, "missing_domains.txt")
	changed, oldBytes, err = writeSyncedMosDNSBlock(missing, []string{"new.example"})
	if err != nil || !changed || oldBytes != nil {
		t.Fatalf("missing file: changed=%v old=%v err=%v", changed, oldBytes, err)
	}
	if err := restoreMosDNSFile(missing, oldBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("rollback of newly-created file did not remove it: %v", err)
	}

	empty := filepath.Join(dir, "empty_domains.txt")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	changed, oldBytes, err = writeSyncedMosDNSBlock(empty, []string{"new.example"})
	if err != nil || !changed || oldBytes == nil {
		t.Fatalf("empty file: changed=%v oldIsNil=%v err=%v", changed, oldBytes == nil, err)
	}
	if err := restoreMosDNSFile(empty, oldBytes); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(empty)
	if err != nil || len(got) != 0 {
		t.Fatalf("empty-file rollback mismatch: len=%d err=%v", len(got), err)
	}
}
