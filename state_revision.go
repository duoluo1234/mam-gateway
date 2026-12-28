package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"strings"
)

// stateRevision returns a deterministic digest of a persisted configuration
// struct. It is exposed by GET endpoints and sent back as base_revision on
// full-state PUTs so stale browser tabs cannot silently overwrite newer data.
func stateRevision(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// staleStateRevision treats a missing base_revision as legacy/API-client
// compatibility. Supplied revisions must exactly match the current state.
func staleStateRevision(current any, base string) bool {
	base = strings.TrimSpace(base)
	if base == "" {
		return false
	}
	cur := stateRevision(current)
	if cur == "" || len(cur) != len(base) {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(cur), []byte(base)) != 1
}
