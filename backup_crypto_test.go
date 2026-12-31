package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPBKDF2SHA256Vector(t *testing.T) {
	// RFC 7914 test vector: P="password", S="salt", c=1, dkLen=32.
	got := pbkdf2SHA256([]byte("password"), []byte("salt"), 1, 32)
	want := []byte{
		0x12, 0x0f, 0xb6, 0xcf, 0xfc, 0xf8, 0xb3, 0x2c, 0x43, 0xe7, 0x22, 0x52,
		0x56, 0xc4, 0xf8, 0x37, 0xa8, 0x65, 0x48, 0xc9, 0x2c, 0xcc, 0x35, 0x48,
		0x08, 0x05, 0x98, 0x7c, 0xb7, 0x0b, 0xe1, 0x7b,
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("pbkdf2 mismatch: %x", got)
	}
}

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestEncryptedBackupRoundTripWrongPasswordTamper(t *testing.T) {
	plain := makeTarGz(t, map[string]string{"etc/mam/cf-tunnel.json": `{"token":"x"}`})
	enc, err := encryptBackupArchive(plain, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !isEncryptedBackup(enc) {
		t.Fatal("encrypted archive not recognised")
	}
	if bytes.Contains(enc, []byte("cf-tunnel")) {
		t.Fatal("plaintext leaked into encrypted archive")
	}
	out, err := decryptBackupArchive(enc, "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(out, plain) {
		t.Fatal("round-trip mismatch")
	}
	if _, err := decryptBackupArchive(enc, "wrong password!!"); !errors.Is(err, errBackupPassword) {
		t.Fatalf("wrong password: got %v", err)
	}
	if _, err := decryptBackupArchive(enc, ""); err == nil {
		t.Fatal("empty password must fail")
	}
	// Tamper ciphertext.
	bad := append([]byte(nil), enc...)
	bad[len(bad)-1] ^= 0xff
	if _, err := decryptBackupArchive(bad, "correct horse battery"); !errors.Is(err, errBackupPassword) {
		t.Fatalf("tampered ciphertext: got %v", err)
	}
	// Tamper header (iterations) -> AAD mismatch.
	badHdr := bytes.Replace(enc, []byte(`"iterations":600000`), []byte(`"iterations":600001`), 1)
	if _, err := decryptBackupArchive(badHdr, "correct horse battery"); !errors.Is(err, errBackupPassword) {
		t.Fatalf("tampered header: got %v", err)
	}
	// Short / missing password refused at encrypt time.
	if _, err := encryptBackupArchive(plain, "short"); err == nil {
		t.Fatal("short password must be refused")
	}
	if _, err := encryptBackupArchive(plain, ""); err == nil {
		t.Fatal("empty password must be refused")
	}
}

func TestEncryptedExportIncludesSecretsPlainExportExcludes(t *testing.T) {
	root := t.TempDir()
	etc := filepath.Join(root, "etc")
	for rel, body := range map[string]string{
		"mam/cf-tunnel.json":       `{"token":"cf-secret"}`,
		"mam/auth.json":            `{"users":[]}`,
		"mam/.bootstrap-token":     "bootstrap-secret",
		"mam/external-access.json": `{"ddns":[]}`,
		"mam/certs/site.key":       "-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----\n",
		"mam/certs/site.crt":       "-----BEGIN CERTIFICATE-----\nx\n-----END CERTIFICATE-----\n",
		"mihomo/config.yaml":       "mixed-port: 7890\n",
		"mihomo/rules-state.json":  `{"subs":[{"url":"https://example.com/sub?token=abc"}]}`,
		"wireguard/wg0.conf":       "[Interface]\nPrivateKey = x\n",
	} {
		p := filepath.Join(etc, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	sources := []string{etc}

	listMembers := func(data []byte) map[string]string {
		gz, err := gzip.NewReader(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		tr := tar.NewReader(gz)
		out := map[string]string{}
		for {
			hdr, err := tr.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := io.ReadAll(tr)
			out[hdr.Name] = string(b)
		}
		return out
	}

	// Default export: secrets excluded, subscription token redacted.
	var plainBuf bytes.Buffer
	if _, err := writeBackupArchiveFromSources(&plainBuf, sources, false); err != nil {
		t.Fatal(err)
	}
	plainMembers := listMembers(plainBuf.Bytes())
	for _, secret := range []string{
		"etc/mam/cf-tunnel.json", "etc/mam/auth.json",
		"etc/mam/external-access.json", "etc/mam/certs/site.key",
		"etc/mihomo/config.yaml", "etc/wireguard/wg0.conf",
	} {
		if _, ok := plainMembers[secret]; ok {
			t.Fatalf("default export leaked %s", secret)
		}
	}
	if strings.Contains(plainMembers["etc/mihomo/rules-state.json"], "token=abc") {
		t.Fatal("default export leaked subscription token")
	}

	// Encrypted full export: secrets in, bootstrap token never.
	var fullBuf bytes.Buffer
	if _, err := writeBackupArchiveFromSources2(&fullBuf, sources, true, true); err != nil {
		t.Fatal(err)
	}
	enc, err := encryptBackupArchive(fullBuf.Bytes(), "export-password-1")
	if err != nil {
		t.Fatal(err)
	}
	dec, err := decryptBackupArchive(enc, "export-password-1")
	if err != nil {
		t.Fatal(err)
	}
	fullMembers := listMembers(dec)
	for _, want := range []string{
		"etc/mam/cf-tunnel.json", "etc/mam/auth.json",
		"etc/mam/external-access.json", "etc/mam/certs/site.key",
		"etc/mihomo/config.yaml", "etc/wireguard/wg0.conf",
	} {
		if _, ok := fullMembers[want]; !ok {
			t.Fatalf("encrypted full export missing %s", want)
		}
	}
	if _, ok := fullMembers["etc/mam/.bootstrap-token"]; ok {
		t.Fatal("bootstrap token must never be exported")
	}
	if !strings.Contains(fullMembers["etc/mihomo/rules-state.json"], "token=abc") {
		t.Fatal("encrypted full export must keep subscription URL intact")
	}

	// Restore: secret files only from decrypted archive.
	archive := makeTarGz(t, map[string]string{
		"etc/mam/auth.json":      `{"users":[]}`,
		"etc/mam/certs/site.key": "-----BEGIN PRIVATE KEY-----\nx\n-----END PRIVATE KEY-----\n",
		"etc/mam/cf-tunnel.json": `{"token":"x"}`,
		"etc/mam/evil.sh":        "#!/bin/sh\nid\n",
	})
	plainRoot := t.TempDir()
	gz, _ := gzip.NewReader(bytes.NewReader(archive))
	res, err := extractConfigSnapshotDetailed(gz, plainRoot)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plainRoot, "etc/mam/auth.json")); !os.IsNotExist(err) {
		t.Fatal("plaintext import must not restore auth.json")
	}
	_ = res

	encRoot := t.TempDir()
	gz, _ = gzip.NewReader(bytes.NewReader(archive))
	res, err = extractConfigSnapshotDetailedMode(gz, encRoot, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"etc/mam/auth.json", "etc/mam/certs/site.key", "etc/mam/cf-tunnel.json"} {
		fi, err := os.Stat(filepath.Join(encRoot, filepath.FromSlash(want)))
		if err != nil {
			t.Fatalf("encrypted import missing %s: %v", want, err)
		}
		if fi.Mode().Perm()&0o077 != 0 {
			t.Fatalf("%s restored with loose mode %o", want, fi.Mode().Perm())
		}
	}
	if _, err := os.Stat(filepath.Join(encRoot, "etc/mam/evil.sh")); !os.IsNotExist(err) {
		t.Fatal("script must never be restored, encrypted or not")
	}
	if res.SkippedTotal == 0 {
		t.Fatal("evil.sh should be reported skipped")
	}
}

func TestEncryptedRestoreOwnConfigPlainSkips(t *testing.T) {
	archive := makeTarGz(t, map[string]string{
		"etc/mihomo/config.yaml": "mixed-port: 7890\nallow-lan: true\nbind-address: '*'\n",
		"etc/wireguard/wg0.conf": "[Interface]\nPrivateKey = x\nPostUp = iptables -A FORWARD -i wg0 -j ACCEPT\n",
	})
	plainRoot := t.TempDir()
	gz, _ := gzip.NewReader(bytes.NewReader(archive))
	res, err := extractConfigSnapshotDetailed(gz, plainRoot)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 0 || res.SkippedTotal != 2 {
		t.Fatalf("plaintext import must skip both, got restored=%d skipped=%d", res.Restored, res.SkippedTotal)
	}
	encRoot := t.TempDir()
	gz, _ = gzip.NewReader(bytes.NewReader(archive))
	res, err = extractConfigSnapshotDetailedMode(gz, encRoot, true)
	if err != nil {
		t.Fatal(err)
	}
	if res.Restored != 2 {
		t.Fatalf("encrypted import must restore own config, got %d skipped=%v", res.Restored, res.Skipped)
	}
}
