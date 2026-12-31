package main

// Encrypted full backup ("include secrets" export).
//
// Wire format (self-describing, tamper-evident):
//
//	MAMBKENC1\n
//	{"version":1,"kdf":"pbkdf2-sha256","iterations":600000,
//	 "salt":"<b64>","nonce":"<b64>","cipher":"aes-256-gcm",
//	 "inner":"tar.gz","secrets_included":true,"created_at":"..."}\n
//	<AES-256-GCM ciphertext of the tar.gz archive>
//
// The magic + header line are bound as GCM additional data, so any
// tampering with KDF parameters, salt or nonce fails authentication
// exactly like a wrong password. PBKDF2-HMAC-SHA256 at 600k iterations
// (OWASP 2023 recommendation) is implemented on stdlib primitives so
// the panel keeps its zero-dependency build.

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	backupEncMagic      = "MAMBKENC1\n"
	backupEncVersion    = 1
	backupKDFIterations = 600_000
	backupMinPassword   = 8
	// Sanity bounds for header-supplied KDF parameters on decrypt: a
	// hostile header must not turn import into a CPU/memory DoS.
	backupKDFMinIter = 100_000
	backupKDFMaxIter = 5_000_000
)

var errBackupPassword = errors.New("备份密码错误或加密包已被篡改")

type backupEncHeader struct {
	Version         int    `json:"version"`
	KDF             string `json:"kdf"`
	Iterations      int    `json:"iterations"`
	Salt            string `json:"salt"`
	Nonce           string `json:"nonce"`
	Cipher          string `json:"cipher"`
	Inner           string `json:"inner"`
	SecretsIncluded bool   `json:"secrets_included"`
	CreatedAt       string `json:"created_at"`
}

// pbkdf2SHA256 is PBKDF2-HMAC-SHA256 (RFC 8018) for a 32-byte key.
func pbkdf2SHA256(password, salt []byte, iterations, keyLen int) []byte {
	hLen := sha256.Size
	blocks := (keyLen + hLen - 1) / hLen
	var dk []byte
	for block := 1; block <= blocks; block++ {
		mac := hmac.New(sha256.New, password)
		mac.Write(salt)
		var idx [4]byte
		binary.BigEndian.PutUint32(idx[:], uint32(block))
		mac.Write(idx[:])
		u := mac.Sum(nil)
		t := make([]byte, len(u))
		copy(t, u)
		for i := 1; i < iterations; i++ {
			mac = hmac.New(sha256.New, password)
			mac.Write(u)
			u = mac.Sum(nil)
			for j := range t {
				t[j] ^= u[j]
			}
		}
		dk = append(dk, t...)
	}
	return dk[:keyLen]
}

func isEncryptedBackup(data []byte) bool {
	return bytes.HasPrefix(data, []byte(backupEncMagic))
}

func validateBackupPassword(password string) error {
	if len([]rune(password)) < backupMinPassword {
		return fmt.Errorf("含私密配置的备份必须设置至少 %d 位密码", backupMinPassword)
	}
	return nil
}

func encryptBackupArchive(plain []byte, password string) ([]byte, error) {
	if err := validateBackupPassword(password); err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	nonce := make([]byte, 12)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	hdr := backupEncHeader{
		Version:         backupEncVersion,
		KDF:             "pbkdf2-sha256",
		Iterations:      backupKDFIterations,
		Salt:            base64.StdEncoding.EncodeToString(salt),
		Nonce:           base64.StdEncoding.EncodeToString(nonce),
		Cipher:          "aes-256-gcm",
		Inner:           "tar.gz",
		SecretsIncluded: true,
		CreatedAt:       time.Now().Format(time.RFC3339),
	}
	hdrJSON, err := json.Marshal(hdr)
	if err != nil {
		return nil, err
	}
	prefix := append([]byte(backupEncMagic), hdrJSON...)
	prefix = append(prefix, '\n')

	key := pbkdf2SHA256([]byte(password), salt, hdr.Iterations, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ct := gcm.Seal(nil, nonce, plain, prefix)
	for i := range key {
		key[i] = 0
	}
	return append(prefix, ct...), nil
}

func decryptBackupArchive(data []byte, password string) ([]byte, error) {
	if !isEncryptedBackup(data) {
		return nil, fmt.Errorf("不是加密备份包")
	}
	if password == "" {
		return nil, fmt.Errorf("这是加密备份包，请输入备份密码")
	}
	rest := data[len(backupEncMagic):]
	nl := bytes.IndexByte(rest, '\n')
	if nl < 0 || nl > 4096 {
		return nil, fmt.Errorf("加密备份包头损坏")
	}
	hdrJSON := rest[:nl]
	var hdr backupEncHeader
	if err := json.Unmarshal(hdrJSON, &hdr); err != nil {
		return nil, fmt.Errorf("加密备份包头损坏")
	}
	if hdr.Version != backupEncVersion || hdr.KDF != "pbkdf2-sha256" ||
		hdr.Cipher != "aes-256-gcm" || hdr.Inner != "tar.gz" {
		return nil, fmt.Errorf("不支持的加密备份格式（version=%d kdf=%q cipher=%q）", hdr.Version, hdr.KDF, hdr.Cipher)
	}
	if hdr.Iterations < backupKDFMinIter || hdr.Iterations > backupKDFMaxIter {
		return nil, fmt.Errorf("加密备份包 KDF 参数异常")
	}
	salt, err := base64.StdEncoding.DecodeString(hdr.Salt)
	if err != nil || len(salt) < 16 || len(salt) > 64 {
		return nil, fmt.Errorf("加密备份包头损坏")
	}
	nonce, err := base64.StdEncoding.DecodeString(hdr.Nonce)
	if err != nil || len(nonce) != 12 {
		return nil, fmt.Errorf("加密备份包头损坏")
	}
	prefix := data[:len(backupEncMagic)+nl+1]
	ct := data[len(prefix):]
	if len(ct) == 0 {
		return nil, fmt.Errorf("加密备份包为空")
	}
	key := pbkdf2SHA256([]byte(password), salt, hdr.Iterations, 32)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	plain, err := gcm.Open(nil, nonce, ct, prefix)
	for i := range key {
		key[i] = 0
	}
	if err != nil {
		return nil, errBackupPassword
	}
	if !strings.HasPrefix(string(plain[:min(2, len(plain))]), "\x1f\x8b") {
		return nil, fmt.Errorf("解密成功但内层不是 tar.gz 备份")
	}
	return plain, nil
}
