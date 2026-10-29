package ingest_test

import (
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/stretchr/testify/assert"
)

func TestComputeFileHash(t *testing.T) {
	data := []byte("hello world")
	hash := ingest.ComputeFileHash(data)
	assert.Equal(t, "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9", hash)
	assert.Len(t, hash, 64)
}

func TestComputeRowHash_DeterminismAndRefFallback(t *testing.T) {
	postedAt := time.Date(2026, 9, 1, 10, 0, 0, 0, time.UTC)

	// With explicit ref
	hash1 := ingest.ComputeRowHash(1, postedAt, -500000, 10000000, "REF-12345", "Transfer ke Alice")
	hash2 := ingest.ComputeRowHash(1, postedAt, -500000, 10000000, "REF-12345", "Different description but same ref")
	assert.Equal(t, hash1, hash2, "row hash must depend on ref when ref is present")

	// Without ref (falls back to rawDescription)
	hash3 := ingest.ComputeRowHash(1, postedAt, -500000, 10000000, "", "Pembayaran QRIS Warung")
	hash4 := ingest.ComputeRowHash(1, postedAt, -500000, 10000000, "   ", "Pembayaran QRIS Warung")
	assert.Equal(t, hash3, hash4, "whitespace ref should fall back to rawDescription")
	assert.NotEqual(t, hash1, hash3)

	// Changing accountID alters hash
	hashAcct2 := ingest.ComputeRowHash(2, postedAt, -500000, 10000000, "REF-12345", "Transfer ke Alice")
	assert.NotEqual(t, hash1, hashAcct2)
}
