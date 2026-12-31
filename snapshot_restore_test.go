package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestExtractConfigSnapshot(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	add := func(name, content string, typ byte) {
		t.Helper()
		size := int64(len(content))
		if typ != tar.TypeReg {
			size = 0
		}
		hdr := &tar.Header{Name: name, Mode: 0o644, Size: size, Typeflag: typ}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(content)); err != nil {
				t.Fatal(err)
			}
		}
	}
	add("etc/mam/auth.json", `{"enabled":true}`, tar.TypeReg)
	add("etc/mam/router-adapter.json", `{"type":"routeros"}`, tar.TypeReg)
	add("etc/mihomo/config.yaml", "mixed-port: 7890\n", tar.TypeReg)
	add("etc/mosdns/rules/hosts.txt", "example.com 1.2.3.4\n", tar.TypeReg)
	add("etc/wireguard/wg0.conf", "[Interface]\n", tar.TypeReg)
	add("etc/mihomo/../../evil", "ignored", tar.TypeReg)
	add("etc/passwd", "ignored", tar.TypeReg)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	root := t.TempDir()
	gzr, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	defer gzr.Close()
	count, err := extractConfigSnapshot(gzr, root)
	if err != nil {
		t.Fatal(err)
	}
	if count != 4 {
		t.Fatalf("restored %d files, want 4", count)
	}
	for _, rel := range []string{"etc/mam/router-adapter.json", "etc/mihomo/config.yaml", "etc/mosdns/rules/hosts.txt", "etc/wireguard/wg0.conf"} {
		fi, err := os.Stat(filepath.Join(root, rel))
		if err != nil {
			t.Fatalf("missing restored file %s: %v", rel, err)
		}
		// Mode is preserved from the archive (0644 here), except
		// secret-bearing files which are capped at 0600.
		want := os.FileMode(0o644)
		if isSecretBackupRel(rel) {
			want = 0o600
		}
		if fi.Mode().Perm() != want {
			t.Fatalf("%s mode = %o, want %o", rel, fi.Mode().Perm(), want)
		}
	}
	for _, rel := range []string{"evil", "etc/passwd", "etc/mam/auth.json"} {
		if _, err := os.Stat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Fatalf("forbidden/excluded path %s was created", rel)
		}
	}
}

func TestShouldSkipBackupFile(t *testing.T) {
	if !shouldSkipBackupFile("/etc/mam/auth.json", "auth.json") {
		t.Fatal("auth.json should be excluded from backup")
	}
	if !shouldSkipBackupFile("/etc/mam/.bootstrap-token", ".bootstrap-token") {
		t.Fatal(".bootstrap-token should be excluded from backup")
	}
	if !shouldSkipBackupFile("/etc/mam/router-adapter.json", "router-adapter.json") {
		t.Fatal("router-adapter.json carries the router password and must be excluded from export")
	}
}
