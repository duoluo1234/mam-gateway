package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHardenProviderCachePermissions(t *testing.T) {
	dir := t.TempDir()
	providers := filepath.Join(dir, "providers")
	if err := os.Mkdir(providers, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(providers, "sub.yaml")
	if err := os.WriteFile(f, []byte("proxies: []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := hardenProviderCachePermissions(providers); err != nil {
		t.Fatal(err)
	}
	dirInfo, err := os.Stat(providers)
	if err != nil {
		t.Fatal(err)
	}
	if dirInfo.Mode().Perm() != 0o700 {
		t.Fatalf("provider dir mode = %o, want 700", dirInfo.Mode().Perm())
	}
	fileInfo, err := os.Stat(f)
	if err != nil {
		t.Fatal(err)
	}
	if fileInfo.Mode().Perm() != 0o600 {
		t.Fatalf("provider file mode = %o, want 600", fileInfo.Mode().Perm())
	}
	// Missing directory is not an error (fresh installs may not have a cache yet).
	if err := hardenProviderCachePermissions(filepath.Join(dir, "missing")); err != nil {
		t.Fatalf("missing provider dir returned error: %v", err)
	}
}
