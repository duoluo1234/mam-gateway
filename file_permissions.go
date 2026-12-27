package main

import (
	"os"
	"path/filepath"
)

// hardenProviderCachePermissions makes the Mihomo provider cache readable only
// by its owner. Providers contain proxy endpoints and credentials (UUIDs,
// passwords, Reality keys). The panel runs as root and so does Mihomo, so
// tightening these files does not affect normal operation.
//
// Service units also set UMask=0077 so newly refreshed provider files inherit
// 0600; this function repairs caches that were already present on disk.
func hardenProviderCachePermissions(providerDir string) error {
	fi, err := os.Stat(providerDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if !fi.IsDir() {
		return nil
	}
	if err := os.Chmod(providerDir, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(providerDir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Best effort: a single file may be replaced concurrently by Mihomo.
		_ = os.Chmod(filepath.Join(providerDir, entry.Name()), 0o600)
	}
	return nil
}
