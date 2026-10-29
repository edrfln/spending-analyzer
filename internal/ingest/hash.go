package ingest

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ComputeFileHash calculates the lowercase SHA-256 hex digest of raw file bytes.
func ComputeFileHash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ComputeRowHash calculates the deterministic row hash for a statement transaction.
// Contract: sha256(fmt.Sprintf("%d|%s|%d|%d|%s", accountID, postedAtRFC3339, amountMinor, balanceMinor, refOrDesc))
// If ref is non-empty, ref is used; otherwise rawDescription is used.
func ComputeRowHash(accountID int64, postedAt time.Time, amountMinor, balanceMinor int64, ref, rawDescription string) string {
	refOrDesc := strings.TrimSpace(ref)
	if refOrDesc == "" {
		refOrDesc = strings.TrimSpace(rawDescription)
	}
	postedAtStr := postedAt.Format(time.RFC3339)
	return ComputeRowHashWithPostedAt(accountID, postedAtStr, amountMinor, balanceMinor, refOrDesc)
}

// ComputeRowHashWithPostedAt calculates row hash when postedAt RFC3339 string and refOrDesc are already resolved.
func ComputeRowHashWithPostedAt(accountID int64, postedAtRFC3339 string, amountMinor, balanceMinor int64, refOrDesc string) string {
	payload := fmt.Sprintf("%d|%s|%d|%d|%s", accountID, postedAtRFC3339, amountMinor, balanceMinor, strings.TrimSpace(refOrDesc))
	sum := sha256.Sum256([]byte(payload))
	return hex.EncodeToString(sum[:])
}
