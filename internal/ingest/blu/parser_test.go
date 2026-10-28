package blu_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/ingest/blu"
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

func TestParse_Sept2026(t *testing.T) {
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	f, err := os.Open(csvPath)
	require.NoError(t, err)
	defer f.Close()

	stmt, err := blu.Parse(f)
	require.NoError(t, err)
	require.NotNil(t, stmt)

	assert.Equal(t, "blu", stmt.AccountProvider)
	assert.Equal(t, "001122334455", stmt.AccountNo)
	assert.Equal(t, "bluAccount", stmt.AccountName)

	// Sept 2026 sample: exactly 82 rows
	assert.Len(t, stmt.Transactions, 82)

	// Total income 14,508,380.50 (= 1450838050 minor units)
	// Total expense 14,916,412.50 (= 1491641250 minor units)
	assert.Equal(t, int64(1450838050), stmt.TotalIncome)
	assert.Equal(t, int64(1491641250), stmt.TotalExpense)

	// Validate sum of rows matches totals exactly
	var calcIncome, calcExpense int64
	for _, tx := range stmt.Transactions {
		if tx.AmountMinor > 0 {
			calcIncome += tx.AmountMinor
		} else {
			calcExpense += -tx.AmountMinor
		}
	}
	assert.Equal(t, int64(1450838050), calcIncome)
	assert.Equal(t, int64(1491641250), calcExpense)
}

func TestParse_TamperAmount(t *testing.T) {
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	lines := strings.Split(string(data), "\n")
	require.Greater(t, len(lines), 15)

	// Tamper amount on row 10 (line index 14)
	tampered := false
	targetRow := 10
	currentTxnRow := 0

	for i, line := range lines {
		if len(line) >= 10 && line[2] == '/' && line[5] == '/' {
			currentTxnRow++
			if currentTxnRow == targetRow {
				// Tamper the amount in this row
				parts := strings.Split(line, ",")
				require.GreaterOrEqual(t, len(parts), 5)
				parts[2] = "-9999999" // altered amount
				lines[i] = strings.Join(parts, ",")
				tampered = true
				break
			}
		}
	}
	require.True(t, tampered, "should have tampered target row")

	tamperedCSV := strings.Join(lines, "\n")
	_, err = blu.Parse(bytes.NewReader([]byte(tamperedCSV)))
	require.Error(t, err)

	var bme *blu.BalanceMismatchError
	require.ErrorAs(t, err, &bme)
	assert.Equal(t, targetRow, bme.Row, "tampering row 10 should report failure on row 10")
}

func TestParse_MayRealSample(t *testing.T) {
	mayPath := "testdata/private/bluAccount_009876543210_01-25Mei2026.csv"
	if _, err := os.Stat(mayPath); os.IsNotExist(err) {
		t.Skip("May real sample not present, skipping")
	}

	f, err := os.Open(mayPath)
	require.NoError(t, err)
	defer f.Close()

	stmt, err := blu.Parse(f)
	require.NoError(t, err)
	require.NotNil(t, stmt)

	assert.Equal(t, "blu", stmt.AccountProvider)
	assert.Equal(t, "009876543210", stmt.AccountNo)
	assert.NotEmpty(t, stmt.Transactions)
}
