package ingest_test

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupTestService(t *testing.T) (*ingest.Service, *store.Store, string, string) {
	t.Helper()
	root := findProjectRoot(t)

	dbPath := filepath.Join(t.TempDir(), "test_ingest.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	uploadsDir := t.TempDir()
	parsersDir := filepath.Join(root, "parsers")

	svc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(parsersDir),
	)

	return svc, st, uploadsDir, parsersDir
}

func TestImport_BluCSV_Success(t *testing.T) {
	svc, st, uploadsDir, _ := setupTestService(t)
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	ctx := context.Background()
	result, err := svc.ImportPath(ctx, 0, csvPath)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "blu", result.Provider)
	assert.Equal(t, int64(1), result.AccountID)
	assert.Equal(t, 82, result.TotalRows)
	assert.Equal(t, 82, result.AddedRows)
	assert.Equal(t, 0, result.SkippedRows)
	assert.NotEmpty(t, result.FileHash)

	// Verify file is saved in uploadsDir/<fileHash>
	uploadFile := filepath.Join(uploadsDir, result.FileHash)
	assert.FileExists(t, uploadFile)

	// Verify DB record in imports
	imp, err := st.Queries().GetImportByID(ctx, result.ImportID)
	require.NoError(t, err)
	assert.Equal(t, result.FileHash, imp.FileHash)
	assert.Equal(t, int64(1), imp.AccountID)

	// Verify DB transactions
	txs, err := st.Queries().ListTransactionsByImport(ctx, result.ImportID)
	require.NoError(t, err)
	assert.Len(t, txs, 82)
}

func TestImport_JagoPDF_Success(t *testing.T) {
	svc, st, uploadsDir, _ := setupTestService(t)
	root := findProjectRoot(t)
	pdfPath := filepath.Join(root, "parsers", "tests", "golden", "jago_sample.pdf")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	result, err := svc.ImportPath(ctx, 0, pdfPath)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "jago", result.Provider)
	assert.Equal(t, int64(2), result.AccountID)
	assert.Equal(t, 4, result.TotalRows)
	assert.Equal(t, 4, result.AddedRows)
	assert.Equal(t, 0, result.SkippedRows)

	assert.FileExists(t, filepath.Join(uploadsDir, result.FileHash))

	txs, err := st.Queries().ListTransactionsByImport(ctx, result.ImportID)
	require.NoError(t, err)
	assert.Len(t, txs, 4)
}

func TestImport_SeaBankPDF_Success(t *testing.T) {
	svc, st, uploadsDir, _ := setupTestService(t)
	root := findProjectRoot(t)
	pdfPath := filepath.Join(root, "parsers", "tests", "golden", "seabank_sample.pdf")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	result, err := svc.ImportPath(ctx, 0, pdfPath)
	require.NoError(t, err)
	require.NotNil(t, result)

	assert.Equal(t, "seabank", result.Provider)
	assert.Equal(t, int64(3), result.AccountID)
	assert.Equal(t, 4, result.TotalRows)
	assert.Equal(t, 4, result.AddedRows)
	assert.Equal(t, 0, result.SkippedRows)

	assert.FileExists(t, filepath.Join(uploadsDir, result.FileHash))

	txs, err := st.Queries().ListTransactionsByImport(ctx, result.ImportID)
	require.NoError(t, err)
	assert.Len(t, txs, 4)
}

func TestImport_ReimportIdempotency(t *testing.T) {
	svc, st, _, _ := setupTestService(t)
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	// Initial import
	res1, err := svc.ImportPath(ctx, 0, csvPath)
	require.NoError(t, err)
	assert.Equal(t, 82, res1.AddedRows)
	assert.Equal(t, 0, res1.SkippedRows)

	// Re-import identical file
	res2, err := svc.ImportPath(ctx, 0, csvPath)
	require.NoError(t, err)
	assert.Equal(t, res1.ImportID, res2.ImportID, "re-import must return existing import ID")
	assert.Equal(t, 0, res2.AddedRows, "re-import must report 0 added rows")
	assert.Equal(t, 82, res2.SkippedRows, "re-import must report all rows skipped")
	assert.Equal(t, 82, res2.TotalRows)

	// Verify database contains exactly 1 import and 82 transactions
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 1, importCount)
	assert.Equal(t, 82, txCount)
}

func TestImport_PartialDuplicateRows(t *testing.T) {
	svc, st, _, _ := setupTestService(t)
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	ctx := context.Background()

	// 1. Ingest full Sept 2026 statement (82 rows)
	res1, err := svc.ImportPath(ctx, 0, csvPath)
	require.NoError(t, err)
	assert.Equal(t, 82, res1.AddedRows)

	// 2. Synthesize an overlapping statement:
	// Different file hash by modifying account number in metadata header line,
	// but keeping the exact same 82 transaction rows.
	raw, err := os.ReadFile(csvPath)
	require.NoError(t, err)
	modifiedCSV := strings.Replace(string(raw), "001122334455", "998877665544", 1)

	// Ingest modified statement targeting account 1 explicitly
	res2, err := svc.ImportBytes(ctx, 1, "blu_overlap.csv", []byte(modifiedCSV))
	require.NoError(t, err)

	// All 82 transaction rows have identical row_hash for account 1 -> all 82 skipped!
	assert.Equal(t, 0, res2.AddedRows)
	assert.Equal(t, 82, res2.SkippedRows)
	assert.Equal(t, 82, res2.TotalRows)

	// Database should have 2 imports, but still exactly 82 transactions
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 2, importCount)
	assert.Equal(t, 82, txCount)
}

func TestImport_TamperedBalanceMismatch_BluCSV_ZeroWriteGuarantee(t *testing.T) {
	svc, st, uploadsDir, _ := setupTestService(t)
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	// Tamper amount on row 10
	lines := strings.Split(string(data), "\n")
	targetRow := 10
	currentTxnRow := 0
	for i, line := range lines {
		if len(line) >= 10 && line[2] == '/' && line[5] == '/' {
			currentTxnRow++
			if currentTxnRow == targetRow {
				parts := strings.Split(line, ",")
				require.GreaterOrEqual(t, len(parts), 5)
				parts[2] = "-99999999" // altered tampered amount
				lines[i] = strings.Join(parts, ",")
				break
			}
		}
	}
	tamperedData := []byte(strings.Join(lines, "\n"))

	ctx := context.Background()
	res, err := svc.ImportBytes(ctx, 0, "tampered.csv", tamperedData)

	// 1. Must return *BalanceError
	require.Error(t, err)
	assert.Nil(t, res)

	var balErr *ingest.BalanceError
	require.ErrorAs(t, err, &balErr)
	assert.Equal(t, 1, balErr.Page)
	assert.Equal(t, targetRow, balErr.Row)
	assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)
	assert.NotEmpty(t, balErr.Error())

	// 2. Zero-Write Guarantee Verification: Database
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "Zero records must be inserted into imports on balance failure")
	assert.Equal(t, 0, txCount, "Zero records must be inserted into transactions on balance failure")

	// 3. Zero-Write Guarantee Verification: File storage
	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files, "Zero files must be written to uploadsDir on balance failure")
}

func TestImport_TamperedBalanceMismatch_JagoPDF_ZeroWriteGuarantee(t *testing.T) {
	svc, st, uploadsDir, parsersDir := setupTestService(t)

	// Generate synthetic tampered Jago PDF using reportlab via python
	tamperedPDF := filepath.Join(t.TempDir(), "jago_tampered.pdf")
	pyScript := fmt.Sprintf(`
from pathlib import Path
from reportlab.lib.pagesizes import letter
from reportlab.pdfgen import canvas

p = Path(%q)
c = canvas.Canvas(str(p), pagesize=letter)
c.setFont("Helvetica-Bold", 14)
c.drawString(30, 750, "Bank Jago")
c.setFont("Helvetica", 10)
c.drawString(30, 730, "No. Kantong : 100234567890")
c.drawString(30, 715, "Nama Kantong : Kantong Utama")
c.drawString(30, 700, "Saldo Awal : 0,00")
c.setFont("Helvetica-Bold", 9)
c.drawString(30, 670, "Tanggal & Waktu")
c.drawString(120, 670, "Sumber/Tujuan")
c.drawString(220, 670, "Rincian Transaksi")
c.drawString(440, 670, "Jumlah")
c.drawString(510, 670, "Saldo")
c.setFont("Helvetica", 9)
# Row 1
c.drawString(30, 640, "01 Okt 2026")
c.drawString(120, 640, "BCA Digital")
c.drawString(220, 640, "Transfer Masuk")
c.drawString(440, 640, "+1.000.000,00")
c.drawString(510, 640, "1.000.000,00")
# Tampered Row 2: -50.000 instead of -39.800
c.drawString(30, 595, "02 Okt 2026")
c.drawString(120, 595, "GoPay")
c.drawString(220, 595, "Pay - GO-FOOD Nuju Coffee")
c.drawString(440, 595, "-50.000")
c.drawString(510, 595, "960.200,00")
c.save()
`, tamperedPDF)

	cmd := exec.Command("uv", "run", "--directory", parsersDir, "python", "-c", pyScript)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generating tampered PDF: %s", string(out))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := svc.ImportPath(ctx, 0, tamperedPDF)

	// 1. Must return *BalanceError reporting page 1, row 2
	require.Error(t, err)
	assert.Nil(t, res)

	var balErr *ingest.BalanceError
	require.ErrorAs(t, err, &balErr)
	assert.Equal(t, 1, balErr.Page)
	assert.Equal(t, 2, balErr.Row)
	assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)

	// 2. Zero-Write Guarantee Verification: Database
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "Zero records in imports on PDF balance failure")
	assert.Equal(t, 0, txCount, "Zero records in transactions on PDF balance failure")

	// 3. Zero-Write Guarantee Verification: File storage
	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files, "Zero files written to uploads on PDF balance failure")
}

func TestImport_TamperedBalanceMismatch_SeaBankPDF_ZeroWriteGuarantee(t *testing.T) {
	svc, st, uploadsDir, parsersDir := setupTestService(t)

	// Generate synthetic tampered SeaBank PDF using reportlab via python
	tamperedPDF := filepath.Join(t.TempDir(), "seabank_tampered.pdf")
	pyScript := fmt.Sprintf(`
from pathlib import Path
from reportlab.lib.pagesizes import letter
from reportlab.pdfgen import canvas

p = Path(%q)
c = canvas.Canvas(str(p), pagesize=letter)
c.setFont("Helvetica-Bold", 14)
c.drawString(30, 750, "PT BANK SEABANK INDONESIA")
c.setFont("Helvetica-Bold", 11)
c.drawString(30, 735, "REKENING KORAN")
c.setFont("Helvetica", 9)
c.drawString(30, 720, "Periode: 01 SEP 2026 sampai 30 SEP 2026")
c.drawString(30, 705, "No. Rekening : 9012345678")
c.drawString(30, 690, "Nama Pemilik : JANE DOE")

c.drawString(320, 735, "Saldo Awal : 5.000.000,00")
c.drawString(320, 720, "Transaksi Keluar : 3.050.000,00")
c.drawString(320, 705, "Transaksi Masuk : 2.500.000,00")
c.drawString(320, 690, "Saldo Akhir : 4.450.000,00")

c.setFont("Helvetica-Bold", 9)
c.drawString(30, 660, "Tanggal")
c.drawString(90, 660, "Rincian Transaksi")
c.drawString(300, 660, "Keluar")
c.drawString(400, 660, "Masuk")
c.drawString(500, 660, "Saldo Akhir")

c.setFont("Helvetica", 9)
# Row 1 (valid)
c.drawString(30, 630, "01 SEP")
c.drawString(90, 630, "Transfer Masuk")
c.drawString(400, 630, "2.000.000,00")
c.drawString(500, 630, "7.000.000,00")
c.drawString(90, 616, "BCA Digital 001122334455")

# Tampered Row 2: Keluar 2.000.000,00 instead of 1.500.000,00 while balance is 5.500.000,00
c.drawString(30, 585, "05 SEP")
c.drawString(90, 585, "Pembayaran Tagihan SpayLater")
c.drawString(300, 585, "2.000.000,00")
c.drawString(500, 585, "5.500.000,00")
c.save()
`, tamperedPDF)

	cmd := exec.Command("uv", "run", "--directory", parsersDir, "python", "-c", pyScript)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generating tampered SeaBank PDF: %s", string(out))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := svc.ImportPath(ctx, 0, tamperedPDF)

	// 1. Must return *BalanceError reporting page 1, row 2
	require.Error(t, err)
	assert.Nil(t, res)

	var balErr *ingest.BalanceError
	require.ErrorAs(t, err, &balErr)
	assert.Equal(t, 1, balErr.Page)
	assert.Equal(t, 2, balErr.Row)
	assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)

	// 2. Zero-Write Guarantee Verification: Database
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "Zero records in imports on SeaBank balance failure")
	assert.Equal(t, 0, txCount, "Zero records in transactions on SeaBank balance failure")

	// 3. Zero-Write Guarantee Verification: File storage
	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files, "Zero files written to uploads on SeaBank balance failure")
}

func TestImport_TamperedBalanceMismatch_JagoPDF_ZeroOpeningBalance_Row1_ZeroWriteGuarantee(t *testing.T) {
	svc, st, uploadsDir, parsersDir := setupTestService(t)

	// Generate synthetic Jago PDF with Saldo Awal : 0,00 and tampered Row 1
	tamperedPDF := filepath.Join(t.TempDir(), "jago_tampered_zero_opening_row1.pdf")
	pyScript := fmt.Sprintf(`
from pathlib import Path
from reportlab.lib.pagesizes import letter
from reportlab.pdfgen import canvas

p = Path(%q)
c = canvas.Canvas(str(p), pagesize=letter)
c.setFont("Helvetica-Bold", 14)
c.drawString(30, 750, "Bank Jago")
c.setFont("Helvetica", 10)
c.drawString(30, 730, "No. Kantong : 100234567890")
c.drawString(30, 715, "Nama Kantong : Kantong Utama")
c.drawString(30, 700, "Saldo Awal : 0,00")
c.setFont("Helvetica-Bold", 9)
c.drawString(30, 670, "Tanggal & Waktu")
c.drawString(120, 670, "Sumber/Tujuan")
c.drawString(220, 670, "Rincian Transaksi")
c.drawString(440, 670, "Jumlah")
c.drawString(510, 670, "Saldo")
c.setFont("Helvetica", 9)
# Tampered Row 1: Amount is +1.000.000,00 but Saldo is 900.000,00 (expected 1.000.000,00 given 0 opening balance)
c.drawString(30, 640, "01 Okt 2026")
c.drawString(120, 640, "BCA Digital")
c.drawString(220, 640, "Transfer Masuk")
c.drawString(440, 640, "+1.000.000,00")
c.drawString(510, 640, "900.000,00")
# Row 2: Subsequent transaction matching Row 1 balance (so error MUST be attributed to Row 1)
c.drawString(30, 595, "02 Okt 2026")
c.drawString(120, 595, "GoPay")
c.drawString(220, 595, "Top Up GoPay")
c.drawString(440, 595, "-50.000")
c.drawString(510, 595, "850.000,00")
c.save()
`, tamperedPDF)

	cmd := exec.Command("uv", "run", "--directory", parsersDir, "python", "-c", pyScript)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generating tampered 0-opening-balance Jago PDF: %s", string(out))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := svc.ImportPath(ctx, 0, tamperedPDF)

	// 1. Must return *BalanceError reporting page 1, row 1 with 0 previous balance
	require.Error(t, err)
	assert.Nil(t, res)

	var balErr *ingest.BalanceError
	require.ErrorAs(t, err, &balErr)
	assert.Equal(t, 1, balErr.Page)
	assert.Equal(t, 1, balErr.Row, "Mismatch must be reported at Row 1")
	assert.Equal(t, int64(0), balErr.PreviousBalance, "Previous balance must be 0")
	assert.Equal(t, int64(100000000), balErr.Amount)
	assert.Equal(t, int64(100000000), balErr.ExpectedBalance)
	assert.Equal(t, int64(90000000), balErr.ActualBalance)
	assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)

	// 2. Zero-Write Guarantee Verification: Database
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "Zero records in imports on 0-opening-balance row 1 balance failure")
	assert.Equal(t, 0, txCount, "Zero records in transactions on 0-opening-balance row 1 balance failure")

	// 3. Zero-Write Guarantee Verification: File storage
	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files, "Zero files written to uploads on 0-opening-balance row 1 balance failure")
}

func TestImport_TamperedBalanceMismatch_SeaBankPDF_ZeroOpeningBalance_Row1_ZeroWriteGuarantee(t *testing.T) {
	svc, st, uploadsDir, parsersDir := setupTestService(t)

	// Generate synthetic SeaBank PDF with Saldo Awal : 0,00 and tampered Row 1
	tamperedPDF := filepath.Join(t.TempDir(), "seabank_tampered_zero_opening_row1.pdf")
	pyScript := fmt.Sprintf(`
from pathlib import Path
from reportlab.lib.pagesizes import letter
from reportlab.pdfgen import canvas

p = Path(%q)
c = canvas.Canvas(str(p), pagesize=letter)
c.setFont("Helvetica-Bold", 14)
c.drawString(30, 750, "PT BANK SEABANK INDONESIA")
c.setFont("Helvetica-Bold", 11)
c.drawString(30, 735, "REKENING KORAN")
c.setFont("Helvetica", 9)
c.drawString(30, 720, "Periode: 01 SEP 2026 sampai 30 SEP 2026")
c.drawString(30, 705, "No. Rekening : 9012345678")
c.drawString(30, 690, "Nama Pemilik : JANE DOE")

c.drawString(320, 735, "Saldo Awal : 0,00")
c.drawString(320, 720, "Transaksi Keluar : 500.000,00")
c.drawString(320, 705, "Transaksi Masuk : 2.000.000,00")
c.drawString(320, 690, "Saldo Akhir : 1.300.000,00")

c.setFont("Helvetica-Bold", 9)
c.drawString(30, 660, "Tanggal")
c.drawString(90, 660, "Rincian Transaksi")
c.drawString(300, 660, "Keluar")
c.drawString(400, 660, "Masuk")
c.drawString(500, 660, "Saldo Akhir")

c.setFont("Helvetica", 9)
# Tampered Row 1: Masuk 2.000.000,00 but Saldo Akhir 1.800.000,00 (expected 2.000.000,00 from 0 opening balance)
c.drawString(30, 630, "01 SEP")
c.drawString(90, 630, "Transfer Masuk")
c.drawString(400, 630, "2.000.000,00")
c.drawString(500, 630, "1.800.000,00")
c.drawString(90, 616, "BCA Digital 001122334455")

# Row 2: Subsequent transaction matching Row 1 balance (so error MUST be attributed to Row 1)
c.drawString(30, 585, "05 SEP")
c.drawString(90, 585, "Pembayaran Tagihan SpayLater")
c.drawString(300, 585, "500.000,00")
c.drawString(500, 585, "1.300.000,00")
c.save()
`, tamperedPDF)

	cmd := exec.Command("uv", "run", "--directory", parsersDir, "python", "-c", pyScript)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, "generating tampered 0-opening-balance SeaBank PDF: %s", string(out))

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	res, err := svc.ImportPath(ctx, 0, tamperedPDF)

	// 1. Must return *BalanceError reporting page 1, row 1 with 0 previous balance
	require.Error(t, err)
	assert.Nil(t, res)

	var balErr *ingest.BalanceError
	require.ErrorAs(t, err, &balErr)
	assert.Equal(t, 1, balErr.Page)
	assert.Equal(t, 1, balErr.Row, "Mismatch must be reported at Row 1")
	assert.Equal(t, int64(0), balErr.PreviousBalance, "Previous balance must be 0")
	assert.Equal(t, int64(200000000), balErr.Amount)
	assert.Equal(t, int64(200000000), balErr.ExpectedBalance)
	assert.Equal(t, int64(180000000), balErr.ActualBalance)
	assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)

	// 2. Zero-Write Guarantee Verification: Database
	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount, "Zero records in imports on SeaBank 0-opening-balance balance failure")
	assert.Equal(t, 0, txCount, "Zero records in transactions on SeaBank 0-opening-balance balance failure")

	// 3. Zero-Write Guarantee Verification: File storage
	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files, "Zero files written to uploads on SeaBank 0-opening-balance balance failure")
}

func TestImport_AccountOverride(t *testing.T) {
	svc, st, _, _ := setupTestService(t)
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	// Create a secondary account (ID 5 or similar)
	ctx := context.Background()
	secAcct, err := st.Queries().CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider:  "blu",
		AccountNo: "999888777",
		Name:      "Secondary Blu Account",
		Kind:      "checking",
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)

	// Import with explicit accountID override
	result, err := svc.ImportPath(ctx, secAcct.ID, csvPath)
	require.NoError(t, err)
	assert.Equal(t, secAcct.ID, result.AccountID)
	assert.Equal(t, secAcct.Name, result.AccountName)

	// Verify transactions are assigned to secAcct.ID
	txs, err := st.Queries().ListTransactionsByAccount(ctx, secAcct.ID)
	require.NoError(t, err)
	assert.Len(t, txs, 82)
}

func TestImport_InvalidFormat_ZeroWrite(t *testing.T) {
	svc, st, uploadsDir, _ := setupTestService(t)
	ctx := context.Background()

	junkData := []byte("Not a valid statement at all! Just some arbitrary garbage text.")
	res, err := svc.ImportBytes(ctx, 0, "garbage.txt", junkData)
	require.Error(t, err)
	require.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
	assert.Nil(t, res)

	var importCount, txCount int
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&importCount))
	require.NoError(t, st.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 0, importCount)
	assert.Equal(t, 0, txCount)

	files, err := os.ReadDir(uploadsDir)
	require.NoError(t, err)
	assert.Empty(t, files)
}

func TestImport_EmptyFile(t *testing.T) {
	svc, _, _, _ := setupTestService(t)
	ctx := context.Background()

	res, err := svc.ImportBytes(ctx, 0, "empty.csv", []byte{})
	require.ErrorIs(t, err, ingest.ErrEmptyFile)
	assert.Nil(t, res)
}
