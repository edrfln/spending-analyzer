package pdfparser_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/ingest/pdfparser"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func findProjectRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod in ancestors")
		}
		dir = parent
	}
}

func TestParse_JagoGolden(t *testing.T) {
	root := findProjectRoot(t)
	parsersDir := filepath.Join(root, "parsers")
	pdfPath := filepath.Join(parsersDir, "tests", "golden", "jago_sample.pdf")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stmt, err := pdfparser.Parse(ctx, parsersDir, pdfPath, "jago")
	require.NoError(t, err)
	require.NotNil(t, stmt)

	assert.Equal(t, "jago", stmt.AccountProvider)
	assert.Equal(t, "100234567890", stmt.AccountNo)
	assert.Equal(t, "Kantong Utama", stmt.AccountName)
	assert.Len(t, stmt.Transactions, 4)

	// Check row 1
	assert.Equal(t, int64(100000000), stmt.Transactions[0].AmountMinor)
	assert.Equal(t, "BCA Digital", stmt.Transactions[0].CounterpartyBank)
	assert.Equal(t, "001122334455", stmt.Transactions[0].CounterpartyAccount)

	// Check row 2 (GoFood)
	assert.Equal(t, int64(-3980000), stmt.Transactions[1].AmountMinor)
	assert.Contains(t, stmt.Transactions[1].RawDescription, "GO-FOOD")
}

func TestParse_SeaBankGolden(t *testing.T) {
	root := findProjectRoot(t)
	parsersDir := filepath.Join(root, "parsers")
	pdfPath := filepath.Join(parsersDir, "tests", "golden", "seabank_sample.pdf")

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	stmt, err := pdfparser.Parse(ctx, parsersDir, pdfPath, "seabank")
	require.NoError(t, err)
	require.NotNil(t, stmt)

	assert.Equal(t, "seabank", stmt.AccountProvider)
	assert.Equal(t, "9012345678", stmt.AccountNo)
	assert.Equal(t, "JANE DOE", stmt.AccountName)
	assert.Len(t, stmt.Transactions, 4)

	// Check row 1
	assert.Equal(t, int64(200000000), stmt.Transactions[0].AmountMinor)
	assert.Equal(t, "BCA Digital", stmt.Transactions[0].CounterpartyBank)

	// Check row 2 (SpayLater)
	assert.Equal(t, int64(-150000000), stmt.Transactions[1].AmountMinor)
	assert.Equal(t, "SpayLater", stmt.Transactions[1].CounterpartyBank)
}
