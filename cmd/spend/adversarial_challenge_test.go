package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAdversarial_CLI_FlagAndInputFuzzing stress-tests CLI handling of non-existent, empty,
// directory, unsupported format files, invalid flags, and account slug/id boundary cases.
func TestAdversarial_CLI_FlagAndInputFuzzing(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	t.Run("NonExistentFile", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, "/nonexistent/path/statement.csv"}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "Error: reading statement file:")
	})

	t.Run("DirectoryAsFile", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, root}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "Error: reading statement file:")
	})

	t.Run("EmptyFile_0Bytes", func(t *testing.T) {
		emptyFile := filepath.Join(t.TempDir(), "empty.csv")
		require.NoError(t, os.WriteFile(emptyFile, []byte{}, 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, emptyFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "empty statement file")
	})

	t.Run("UnsupportedFormat_PlainText", func(t *testing.T) {
		plainTextFile := filepath.Join(t.TempDir(), "random.txt")
		require.NoError(t, os.WriteFile(plainTextFile, []byte("Hello world, this is a plain text file not a bank statement."), 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, plainTextFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "unsupported statement format")
	})

	t.Run("UnsupportedFormat_JSON", func(t *testing.T) {
		jsonFile := filepath.Join(t.TempDir(), "data.json")
		require.NoError(t, os.WriteFile(jsonFile, []byte(`{"transactions": [{"amount": 1000}]}`), 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, jsonFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "unsupported statement format")
	})

	t.Run("UnsupportedFormat_BinaryGarbage", func(t *testing.T) {
		binFile := filepath.Join(t.TempDir(), "random.bin")
		require.NoError(t, os.WriteFile(binFile, []byte{0xDE, 0xAD, 0xBE, 0xEF, 0x00, 0x11, 0x22, 0x33}, 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, binFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "unsupported statement format")
	})

	t.Run("MalformedFlag_UnknownFlag", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--invalid-flag", bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "flag provided but not defined")
	})

	t.Run("AccountResolution_NegativeID", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "-5", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "account provider \"-5\" not found")
	})

	t.Run("AccountResolution_ZeroID", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "0", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "account provider \"0\" not found")
	})

	t.Run("AccountResolution_LargeOutOfRangeID", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "999999999999999999999999999999999999", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "account provider")
	})

	t.Run("AccountResolution_CaseInsensitiveSlug", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "BLU", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "provider: blu, ID: 1")
	})

	t.Run("AccountResolution_WhitespacePaddedSlug", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "  blu  ", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "provider: blu, ID: 1")
	})

	t.Run("AccountResolution_EmptyWhitespaceSlug_AutoDetects", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "   ", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "Blu (BCA Digital)")
	})
}

// TestAdversarial_Accounts_Subcommand_AfterImport verifies account table rendering before and after
// statement ingestion, specifically checking LAST_IMPORTED_AT and IMPORTED_UPTO timestamps.
func TestAdversarial_Accounts_Subcommand_AfterImport(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	// 1. Check accounts before any import
	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"accounts", "--db", dbPath}, &stdout, &stderr)
	require.Equal(t, 0, code)
	beforeOut := stdout.String()
	assert.Contains(t, beforeOut, "blu")
	assert.Contains(t, beforeOut, "Blu (BCA Digital)")

	// 2. Import statement
	stdout.Reset()
	stderr.Reset()
	code = run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
	require.Equal(t, 0, code)

	// 3. Check accounts after import
	stdout.Reset()
	stderr.Reset()
	code = run(ctx, []string{"accounts", "--db", dbPath}, &stdout, &stderr)
	require.Equal(t, 0, code)
	afterOut := stdout.String()

	// Ensure blu account row reflects the import
	lines := strings.Split(afterOut, "\n")
	var bluLine string
	for _, l := range lines {
		if strings.Contains(l, "blu") && strings.Contains(l, "Blu (BCA Digital)") {
			bluLine = l
			break
		}
	}
	require.NotEmpty(t, bluLine, "blu account row should exist in output")
	t.Logf("Blu account line after import: %s", bluLine)
	assert.Contains(t, bluLine, "2026-09-30", "IMPORTED_UPTO should reflect 2026-09-30")
}

// TestAdversarial_ZeroWriteGuarantee_MultipleSynthesizedTamperedStatements synthesizes three different
// corrupted statements (opening balance corrupted, mid-statement amount corrupted, closing balance corrupted)
// and asserts that in every case, exit code is 1, balance error is detailed to stderr, zero rows are inserted in DB,
// and zero files are created in uploads.
func TestAdversarial_ZeroWriteGuarantee_MultipleSynthesizedTamperedStatements(t *testing.T) {
	root := findProjectRoot(t)
	originalCSVBytes, err := os.ReadFile(filepath.Join(root, "testdata", "blu_sept_2026.csv"))
	require.NoError(t, err)

	ctx := context.Background()

	t.Run("SynthesizedTamper_CorruptedOpeningBalance", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		// Tamper Saldo Awal from 10000000 to 20000000
		corrupted := strings.Replace(string(originalCSVBytes), "Saldo Awal / Initial Balance,:,10000000,,", "Saldo Awal / Initial Balance,:,20000000,,", 1)
		require.NotEqual(t, string(originalCSVBytes), corrupted)
		tamperedFile := filepath.Join(t.TempDir(), "corrupted_opening.csv")
		require.NoError(t, os.WriteFile(tamperedFile, []byte(corrupted), 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, tamperedFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)

		errOut := stderr.String()
		assert.Contains(t, errOut, "balance mismatch")
		assert.Contains(t, errOut, "Row:              1")

		// Verify zero-write guarantee in DB
		st, err := store.Open(dbPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount)
		assert.Equal(t, 0, txCount)

		// Verify zero upload files
		entries, err := os.ReadDir(uploadsDir)
		if err == nil {
			assert.Empty(t, entries)
		}
	})

	t.Run("SynthesizedTamper_MidStatementCorruptedAmount", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		// Modify a line in the middle of the statement (line with -250000)
		corrupted := strings.Replace(string(originalCSVBytes), "-250000,Pengeluaran", "-250001,Pengeluaran", 1)
		require.NotEqual(t, string(originalCSVBytes), corrupted)

		tamperedFile := filepath.Join(t.TempDir(), "corrupted_mid.csv")
		require.NoError(t, os.WriteFile(tamperedFile, []byte(corrupted), 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, tamperedFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)

		errOut := stderr.String()
		assert.Contains(t, errOut, "balance mismatch")

		// Verify zero-write guarantee
		st, err := store.Open(dbPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount)
		assert.Equal(t, 0, txCount)

		entries, err := os.ReadDir(uploadsDir)
		if err == nil {
			assert.Empty(t, entries)
		}
	})

	t.Run("SynthesizedTamper_ClosingTransactionCorruptedBalance", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		// Corrupt the balance on the very last transaction row (line 87 in CSV)
		lines := strings.Split(string(originalCSVBytes), "\n")
		// Find last transaction line ending with 9591968
		tamperedLines := make([]string, len(lines))
		copy(tamperedLines, lines)
		for i := len(tamperedLines) - 1; i >= 0; i-- {
			if strings.Contains(tamperedLines[i], "9591968") {
				tamperedLines[i] = strings.Replace(tamperedLines[i], "9591968", "9999999", 1)
				break
			}
		}
		tamperedFile := filepath.Join(t.TempDir(), "corrupted_closing.csv")
		require.NoError(t, os.WriteFile(tamperedFile, []byte(strings.Join(tamperedLines, "\n")), 0644))

		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, tamperedFile}, &stdout, &stderr)
		assert.Equal(t, 1, code)

		errOut := stderr.String()
		assert.Contains(t, errOut, "balance mismatch")
		assert.Contains(t, errOut, "Row:              82")

		// Verify zero-write guarantee
		st, err := store.Open(dbPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount)
		assert.Equal(t, 0, txCount)

		entries, err := os.ReadDir(uploadsDir)
		if err == nil {
			assert.Empty(t, entries)
		}
	})

	t.Run("TamperedStatement_DoesNotCorruptExistingHistory", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)
		bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
		tamperedCSV := filepath.Join(root, "testdata", "blu_sept_2026_tampered.csv")

		// 1. Initial valid import
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		require.Equal(t, 0, code)

		// 2. Tampered import attempt
		stdout.Reset()
		stderr.Reset()
		code = run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, tamperedCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)

		// 3. Database must retain exactly the 1 valid import and 82 transactions, nothing more
		st, err := store.Open(dbPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 1, impCount, "database must have exactly 1 import")
		assert.Equal(t, 82, txCount, "database must have exactly 82 transactions")

		// Uploads directory must contain only 1 valid file
		entries, err := os.ReadDir(uploadsDir)
		require.NoError(t, err)
		assert.Len(t, entries, 1, "only 1 file should exist in uploads")
	})
}

// TestAdversarial_IdempotencyAndConcurrencyStress rigorously tests rapid repeated imports
// and concurrent in-process and subprocess execution under SQLite WAL locking.
func TestAdversarial_IdempotencyAndConcurrencyStress(t *testing.T) {
	root := findProjectRoot(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	t.Run("RapidRepeatedImports_5Times", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		for i := 1; i <= 5; i++ {
			var stdout, stderr bytes.Buffer
			code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
			assert.Equal(t, 0, code, "iteration %d failed: %s", i, stderr.String())

			out := stdout.String()
			if i == 1 {
				assert.Contains(t, out, "Added: 82, Skipped: 0")
			} else {
				assert.Contains(t, out, "Added: 0, Skipped: 82")
			}
		}

		st, err := store.Open(dbPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 1, impCount)
		assert.Equal(t, 82, txCount)
	})

	t.Run("ConcurrentInProcessGoroutines_10Workers", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		uriPath := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_txlock=immediate", dbPath)

		// Pre-initialize store so migrations are done
		initStore, err := store.Open(uriPath)
		require.NoError(t, err)
		require.NoError(t, initStore.Close())

		const workers = 10
		var wg sync.WaitGroup
		wg.Add(workers)

		codes := make([]int, workers)
		outputs := make([]string, workers)
		errOutputs := make([]string, workers)

		for i := 0; i < workers; i++ {
			go func(idx int) {
				defer wg.Done()
				var stdout, stderr bytes.Buffer
				c := run(ctx, []string{"import", "--db", uriPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
				codes[idx] = c
				outputs[idx] = stdout.String()
				errOutputs[idx] = stderr.String()
			}(i)
		}

		wg.Wait()

		for i, c := range codes {
			assert.Equal(t, 0, c, "worker %d failed with stderr: %s", i, errOutputs[i])
		}

		// Verify database state: exactly 1 import and 82 transactions
		st, err := store.Open(uriPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 1, impCount, "exactly 1 import record must exist")
		assert.Equal(t, 82, txCount, "exactly 82 transactions must exist")
	})

	t.Run("ConcurrentSubprocesses_5Processes", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)

		uriPath := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_txlock=immediate", dbPath)

		// Pre-initialize store
		initStore, err := store.Open(uriPath)
		require.NoError(t, err)
		require.NoError(t, initStore.Close())

		// Build spend binary
		binPath := filepath.Join(t.TempDir(), "spend_concurrent_bin")
		buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/spend")
		buildCmd.Dir = root
		buildOut, err := buildCmd.CombinedOutput()
		require.NoError(t, err, "go build failed: %s", string(buildOut))

		const procs = 5
		var wg sync.WaitGroup
		wg.Add(procs)

		cmdErrors := make([]error, procs)
		cmdOutputs := make([]string, procs)

		for i := 0; i < procs; i++ {
			go func(idx int) {
				defer wg.Done()
				cmd := exec.Command(binPath, "import", "--db", uriPath, "--uploads-dir", uploadsDir, bluCSV)
				out, err := cmd.CombinedOutput()
				cmdErrors[idx] = err
				cmdOutputs[idx] = string(out)
			}(i)
		}

		wg.Wait()

		for i, err := range cmdErrors {
			assert.NoError(t, err, "subprocess %d failed with output: %s", i, cmdOutputs[i])
		}

		// Verify DB consistency
		st, err := store.Open(uriPath)
		require.NoError(t, err)
		defer st.Close()

		var impCount, txCount int
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 1, impCount, "concurrent subprocesses: exactly 1 import record")
		assert.Equal(t, 82, txCount, "concurrent subprocesses: exactly 82 transactions")
	})
}
