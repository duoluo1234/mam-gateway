package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMihomoSecretFromConfigIgnoresNestedSecret(t *testing.T) {
	cfg := "mixed-port: 7890\nproxy-providers:\n  example:\n    secret: nested\n"
	if got := mihomoSecretFromConfig(cfg); got != "" {
		t.Fatalf("nested secret must not be used, got %q", got)
	}
	if got := mihomoSecretFromConfig("secret: \"abc123\"\n"); got != "abc123" {
		t.Fatalf("top-level secret = %q", got)
	}
}

func TestSetMihomoSecretInConfig(t *testing.T) {
	cfg := "mixed-port: 7890\nexternal-controller: 127.0.0.1:9090\nallow-lan: false\n"
	updated := setMihomoSecretInConfig(cfg, "new-secret")
	if !strings.Contains(updated, "secret: \"new-secret\"\n") {
		t.Fatalf("secret was not inserted: %s", updated)
	}
	if got := mihomoSecretFromConfig(updated); got != "new-secret" {
		t.Fatalf("round-trip secret = %q", got)
	}
	replaced := setMihomoSecretInConfig(updated, "next-secret")
	if strings.Count(replaced, "\nsecret:") != 1 || mihomoSecretFromConfig(replaced) != "next-secret" {
		t.Fatalf("secret replacement failed: %s", replaced)
	}
}

func TestEnsureMihomoControllerSecretPersists(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("mixed-port: 7890\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	oldFlag := *mihomoSecret
	*mihomoSecret = ""
	defer func() { *mihomoSecret = oldFlag }()

	generated, changed, err := ensureMihomoControllerSecret(path)
	if err != nil {
		t.Fatal(err)
	}
	if !changed || len(generated) != 64 {
		t.Fatalf("generated=%q changed=%v", generated, changed)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config permissions = %o, want 600", info.Mode().Perm())
	}
	again, changedAgain, err := ensureMihomoControllerSecret(path)
	if err != nil || changedAgain || again != generated {
		t.Fatalf("second read: secret=%q changed=%v err=%v", again, changedAgain, err)
	}
}
