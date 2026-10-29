package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/store"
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
			t.Fatal("could not locate project root with go.mod")
		}
		dir = parent
	}
}

func setupTestEnvironment(t *testing.T) (string, string) {
	t.Helper()
	tempDir := t.TempDir()
	dbPath := filepath.Join(tempDir, "spending_test.db")
	uploadsDir := filepath.Join(tempDir, "uploads")
	return dbPath, uploadsDir
}

func TestCLI_Import_Success_BluCSV(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	var stdout, stderr bytes.Buffer
	ctx := context.Background()
	args := []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}

	code := run(ctx, args, &stdout, &stderr)
	assert.Equal(t, 0, code, "stderr: %s", stderr.String())

	out := stdout.String()
	assert.Contains(t, out, "Statement imported successfully:")
	assert.Contains(t, out, "Account:         Blu (BCA Digital)")
	assert.Contains(t, out, "provider: blu")
	assert.Contains(t, out, "Date Range:      2026-09-01 to 2026-09-30")
	assert.Contains(t, out, "Opening Balance: Rp 10.000.000,00 (1000000000 cents)")
	assert.Contains(t, out, "Closing Balance: Rp 9.591.968,00 (959196800 cents)")
	assert.Contains(t, out, "Total Rows:      82 (Added: 82, Skipped: 0)")
	assert.Contains(t, out, "File Hash:")

	// Verify database state
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	defer st.Close()

	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 1, importCount)
	assert.Equal(t, 82, txCount)

	// Idempotency verification: re-importing the same statement
	stdout.Reset()
	stderr.Reset()
	code2 := run(ctx, args, &stdout, &stderr)
	assert.Equal(t, 0, code2, "re-import must succeed with exit code 0")
	assert.Contains(t, stdout.String(), "Total Rows:      82 (Added: 0, Skipped: 82)")

	// Database count should remain unchanged
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 1, importCount)
	assert.Equal(t, 82, txCount)
}

func TestCLI_Import_AccountFlag(t *testing.T) {
	root := findProjectRoot(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	t.Run("ValidSlug", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "blu", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "provider: blu, ID: 1")
	})

	t.Run("ValidID", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "1", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "provider: blu, ID: 1")
	})

	t.Run("InvalidSlug_Exit1", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "invalid_slug", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "account provider \"invalid_slug\" not found")
	})

	t.Run("NonExistentID_Exit1", func(t *testing.T) {
		dbPath, uploadsDir := setupTestEnvironment(t)
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--account", "99999", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "account ID 99999 not found")
	})
}

func TestCLI_Import_TamperedBalance_Exit1_DetailedError(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	tamperedCSV := filepath.Join(root, "testdata", "blu_sept_2026_tampered.csv")

	var stdout, stderr bytes.Buffer
	ctx := context.Background()
	args := []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, tamperedCSV}

	code := run(ctx, args, &stdout, &stderr)
	assert.Equal(t, 1, code, "tampered balance check must exit with code 1")

	errOut := stderr.String()
	assert.Contains(t, errOut, "Error: statement rejected due to balance mismatch")
	assert.Contains(t, errOut, "Page:             1")
	assert.Contains(t, errOut, "Row:              10")
	assert.Contains(t, errOut, "Previous Balance: Rp 18.727.415,60 (1872741560 cents)")
	assert.Contains(t, errOut, "Amount:           -Rp 99.999.999,00 (-9999999900 cents)")
	assert.Contains(t, errOut, "Expected Balance: -Rp 81.272.583,40 (-8127258340 cents)")
	assert.Contains(t, errOut, "Actual Balance:   Rp 15.727.415,60 (1572741560 cents)")

	// Zero-write guarantee verification
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	defer st.Close()

	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "zero imports recorded on balance error")
	assert.Equal(t, 0, txCount, "zero transactions recorded on balance error")

	// No file saved in uploads
	if entries, err := os.ReadDir(uploadsDir); err == nil {
		assert.Empty(t, entries, "zero upload files recorded on balance error")
	}
}

func TestCLI_Import_MissingArguments_And_Errors(t *testing.T) {
	dbPath, uploadsDir := setupTestEnvironment(t)
	ctx := context.Background()

	t.Run("MissingFileArg", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "Error: missing statement file argument")
	})

	t.Run("NonExistentFile", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, "/path/to/missing_file.csv"}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "Error: reading statement file:")
	})

	t.Run("NoArgumentsAtAll", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "Usage:")
	})

	t.Run("UnknownSubcommand", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"unknown-subcmd"}, &stdout, &stderr)
		assert.Equal(t, 1, code)
		assert.Contains(t, stderr.String(), "unknown command: unknown-subcmd")
	})

	t.Run("HelpFlag", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := run(ctx, []string{"help"}, &stdout, &stderr)
		assert.Equal(t, 0, code)
		assert.Contains(t, stdout.String(), "Usage:")
	})
}

func TestCLI_Accounts_Subcommand(t *testing.T) {
	dbPath, _ := setupTestEnvironment(t)
	ctx := context.Background()

	var stdout, stderr bytes.Buffer
	code := run(ctx, []string{"accounts", "--db", dbPath}, &stdout, &stderr)
	assert.Equal(t, 0, code, "stderr: %s", stderr.String())

	out := stdout.String()
	assert.Contains(t, out, "PROVIDER")
	assert.Contains(t, out, "blu")
	assert.Contains(t, out, "jago")
	assert.Contains(t, out, "seabank")
	assert.Contains(t, out, "gopay")
}

func TestCLI_Recompute_Subcommand(t *testing.T) {
	dbPath, _ := setupTestEnvironment(t)
	var stdout, stderr bytes.Buffer
	code := run(context.Background(), []string{"recompute", "--db", dbPath}, &stdout, &stderr)
	assert.Equal(t, 0, code, "stderr: %s", stderr.String())
	assert.Contains(t, stdout.String(), "recomputed successfully")
}

func TestCLI_Binary_SubprocessExecution(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	// Compile CLI binary to temp directory
	binPath := filepath.Join(t.TempDir(), "spend_test_bin")
	buildCmd := exec.Command("go", "build", "-o", binPath, "./cmd/spend")
	buildCmd.Dir = root
	out, err := buildCmd.CombinedOutput()
	require.NoError(t, err, "go build failed: %s", string(out))

	// 1. Success execution returns exit 0
	cmdSuccess := exec.Command(binPath, "import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV)
	successOut, err := cmdSuccess.CombinedOutput()
	assert.NoError(t, err, "subprocess exit 0 expected: %s", string(successOut))
	assert.Contains(t, string(successOut), "Statement imported successfully:")

	// 2. Missing arguments returns exit 1
	cmdFail := exec.Command(binPath, "import")
	failOut, err := cmdFail.CombinedOutput()
	assert.Error(t, err, "subprocess exit 1 expected on missing file")
	assert.Contains(t, string(failOut), "missing statement file argument")
}

func TestCLI_Delete_Subcommand(t *testing.T) {
	root := findProjectRoot(t)
	dbPath, uploadsDir := setupTestEnvironment(t)
	bluCSV := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	// 1. Import a statement first
	var importOut, importErr bytes.Buffer
	code := run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &importOut, &importErr)
	require.Equal(t, 0, code, "import failed: %s", importErr.String())

	// 2. Delete with missing flags returns exit 1
	var delFailOut, delFailErr bytes.Buffer
	code = run(ctx, []string{"delete", "--db", dbPath}, &delFailOut, &delFailErr)
	assert.Equal(t, 1, code)
	assert.Contains(t, delFailErr.String(), "specify either --import <id> or --all")

	// 3. Delete specific import ID 1 succeeds
	var delOut, delErr bytes.Buffer
	code = run(ctx, []string{"delete", "--db", dbPath, "--import", "1"}, &delOut, &delErr)
	assert.Equal(t, 0, code, "delete failed: %s", delErr.String())
	assert.Contains(t, delOut.String(), "Successfully deleted import 1")

	// 4. Re-import and delete with --all
	code = run(ctx, []string{"import", "--db", dbPath, "--uploads-dir", uploadsDir, bluCSV}, &importOut, &importErr)
	require.Equal(t, 0, code)

	var delAllOut, delAllErr bytes.Buffer
	code = run(ctx, []string{"delete", "--db", dbPath, "--all"}, &delAllOut, &delAllErr)
	assert.Equal(t, 0, code, "delete all failed: %s", delAllErr.String())
	assert.Contains(t, delAllOut.String(), "Successfully deleted all")
}
