package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
)

// TestChallenger_AdversarialUploadInputs empirically stress-tests the API against malformed,
// missing, empty, random, and oversized upload payloads.
func TestChallenger_AdversarialUploadInputs(t *testing.T) {
	rig := setupTestRig(t)

	t.Run("CorruptMultipartBoundary", func(t *testing.T) {
		corruptedBody := bytes.NewBufferString("--corrupt-boundary\r\nContent-Disposition: form-data; name=\"file\"; filename=\"test.csv\"\r\n\r\ncorrupted")
		req := httptest.NewRequest(http.MethodPost, "/api/imports", corruptedBody)
		req.Header.Set("Content-Type", "multipart/form-data; boundary=this-boundary-does-not-match")

		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&errResp))
		assert.Equal(t, "bad_request", errResp.Error)
		require.NotNil(t, errResp.Message)
		assert.Contains(t, *errResp.Message, "invalid multipart form")
	})

	t.Run("MissingFilePart", func(t *testing.T) {
		var body bytes.Buffer
		writer := multipart.NewWriter(&body)
		require.NoError(t, writer.WriteField("account_id", "1"))
		require.NoError(t, writer.WriteField("other_field", "value"))
		require.NoError(t, writer.Close())

		req := httptest.NewRequest(http.MethodPost, "/api/imports", &body)
		req.Header.Set("Content-Type", writer.FormDataContentType())

		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&errResp))
		assert.Equal(t, "bad_request", errResp.Error)
		require.NotNil(t, errResp.Message)
		assert.Contains(t, *errResp.Message, "multipart form field 'file' is required")
	})

	t.Run("ZeroByteFile_AssertHTTP400", func(t *testing.T) {
		req := createMultipartRequest(t, "/api/imports", "file", "zero.csv", []byte{}, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&errResp))
		assert.Equal(t, "bad_request", errResp.Error)
		require.NotNil(t, errResp.Message)
		assert.Contains(t, *errResp.Message, "statement file is empty")
	})

	t.Run("RandomBinaryGarbage_AssertUnsupportedFormat", func(t *testing.T) {
		randomBytes := make([]byte, 4096)
		for i := range randomBytes {
			randomBytes[i] = byte((i*37 + 13) % 256)
		}

		req := createMultipartRequest(t, "/api/imports", "file", "random.bin", randomBytes, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusBadRequest, res.StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&errResp))
		assert.Equal(t, "unsupported_format", errResp.Error)
		require.NotNil(t, errResp.Message)
		assert.Contains(t, *errResp.Message, "unsupported statement format")
	})

	t.Run("MassivePayload_Exceeding32MB_NoPanicOrLeak", func(t *testing.T) {
		// Create a 33 MB payload exceeding the 20 MB upload cap
		const size33MB = 33 * 1024 * 1024
		massiveData := make([]byte, size33MB)
		for i := 0; i < 1024; i++ {
			massiveData[i] = byte(i % 256)
		}

		req := createMultipartRequest(t, "/api/imports", "file", "massive.bin", massiveData, nil)
		rec := httptest.NewRecorder()

		// Assert execution finishes gracefully without panic
		assert.NotPanics(t, func() {
			rig.router.ServeHTTP(rec, req)
		})

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusRequestEntityTooLarge, res.StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(res.Body).Decode(&errResp))
		assert.Equal(t, "file_too_large", errResp.Error)

		// Verify zero-write and zero-leak in uploadsDir
		files, err := os.ReadDir(rig.uploadsDir)
		require.NoError(t, err)
		assert.Empty(t, files, "Uploads directory must not persist rejected oversized uploads")
	})
}

// TestChallenger_TamperedBalance_OneCentMismatch stress-tests running balance validation
// with exactly a 1-cent discrepancy, verifying HTTP 422, exact BalanceMismatchError payload,
// and the Zero-Write Guarantee.
func TestChallenger_TamperedBalance_OneCentMismatch(t *testing.T) {
	t.Run("BluCSV_OneCentMismatch", func(t *testing.T) {
		rig := setupTestRig(t)
		csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
		rawCSV, err := os.ReadFile(csvPath)
		require.NoError(t, err)

		// Row 1 originally:
		// 01/09/2026,Transfer Masuk | PT EXAMPLE EMPLOYER | SALARY-0926,14000000,Pemasukan,24000000
		// Tamper balance from 24000000 to 24000000.01 (differs by exactly 1 cent / 1 minor unit)
		content := string(rawCSV)
		crlf := strings.Contains(content, "\r\n")
		newline := "\n"
		if crlf {
			newline = "\r\n"
		}
		lines := strings.Split(content, newline)
		tampered := false
		for i, line := range lines {
			if strings.HasPrefix(line, "01/09/2026,Transfer Masuk") {
				parts := strings.Split(line, ",")
				parts[4] = "24000000.01" // exactly +1 cent
				lines[i] = strings.Join(parts, ",")
				tampered = true
				break
			}
		}
		require.True(t, tampered, "Target line in blu CSV must be found and tampered")
		tamperedCSV := []byte(strings.Join(lines, newline))

		req := createMultipartRequest(t, "/api/imports", "file", "blu_1cent_mismatch.csv", tamperedCSV, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		// 1. Assert HTTP 422
		assert.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
		assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

		// 2. Assert BalanceMismatchError structure
		var balErr gen.BalanceMismatchError
		require.NoError(t, json.NewDecoder(res.Body).Decode(&balErr))
		assert.Equal(t, "balance_mismatch", balErr.Error)
		assert.Equal(t, 1, balErr.Page)
		assert.Equal(t, 1, balErr.Row)
		assert.Equal(t, int64(1000000000), balErr.PreviousBalance)
		assert.Equal(t, int64(1400000000), balErr.Amount)
		assert.Equal(t, int64(2400000000), balErr.ExpectedBalance)
		assert.Equal(t, int64(2400000001), balErr.ActualBalance)
		assert.Equal(t, int64(1), int64(math.Abs(float64(balErr.ActualBalance-balErr.ExpectedBalance))))
		assert.NotEmpty(t, balErr.Message)

		// 3. Strict Zero-Write Guarantee Verification
		var impCount, txCount int
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount, "Database imports count must be 0")
		assert.Equal(t, 0, txCount, "Database transactions count must be 0")

		files, err := os.ReadDir(rig.uploadsDir)
		require.NoError(t, err)
		assert.Empty(t, files, "Uploads directory must have 0 persisted files")
	})

	t.Run("JagoPDF_OneCentMismatch", func(t *testing.T) {
		rig := setupTestRig(t)

		tamperedPDF := filepath.Join(t.TempDir(), "jago_1cent_tampered.pdf")
		// Generate PDF with exactly 1-cent discrepancy on Row 2:
		// Row 1: Prev=0, Amt=+1.000.000,00 -> Bal=1.000.000,00 (100000000 minor units)
		// Row 2: Amt=-50.000,00 (-5000000 minor units)
		// Expected Bal = 950.000,00 (95000000 minor units)
		// Tampered Bal = 950.000,01 (95000001 minor units) -> 1 cent / 1 minor unit mismatch!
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
# Tampered Row 2: Expected 950.000,00, tampered to 950.000,01
c.drawString(30, 595, "02 Okt 2026")
c.drawString(120, 595, "GoPay")
c.drawString(220, 595, "Pay - GO-FOOD Nuju Coffee")
c.drawString(440, 595, "-50.000,00")
c.drawString(510, 595, "950.000,01")
c.save()
`, tamperedPDF)

		cmd := exec.Command("uv", "run", "--directory", filepath.Join(rig.rootDir, "parsers"), "python", "-c", pyScript)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "generating tampered PDF: %s", string(out))

		tamperedData, err := os.ReadFile(tamperedPDF)
		require.NoError(t, err)

		req := createMultipartRequest(t, "/api/imports", "file", "jago_1cent_tampered.pdf", tamperedData, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		// 1. Assert HTTP 422
		assert.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)

		// 2. Assert BalanceMismatchError payload
		var balErr gen.BalanceMismatchError
		require.NoError(t, json.NewDecoder(res.Body).Decode(&balErr))
		assert.Equal(t, "balance_mismatch", balErr.Error)
		assert.Equal(t, 1, balErr.Page)
		assert.Equal(t, 2, balErr.Row)
		assert.Equal(t, int64(100000000), balErr.PreviousBalance)
		assert.Equal(t, int64(-5000000), balErr.Amount)
		assert.Equal(t, int64(95000000), balErr.ExpectedBalance)
		assert.Equal(t, int64(95000001), balErr.ActualBalance)
		assert.Equal(t, int64(1), int64(math.Abs(float64(balErr.ActualBalance-balErr.ExpectedBalance))))

		// 3. Strict Zero-Write Guarantee Verification
		var impCount, txCount int
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount, "Database imports count must be 0")
		assert.Equal(t, 0, txCount, "Database transactions count must be 0")

		files, err := os.ReadDir(rig.uploadsDir)
		require.NoError(t, err)
		assert.Empty(t, files, "Uploads directory must have 0 persisted files")
	})
}

// TestChallenger_Idempotency_And_AccountOverride verifies that duplicate statement uploads
// are strictly idempotent (0 added, all skipped) and tests explicit account_id overrides vs auto-sniffing.
func TestChallenger_Idempotency_And_AccountOverride(t *testing.T) {
	rig := setupTestRig(t)
	csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	// Step 1: First upload of valid statement
	req1 := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	rec1 := httptest.NewRecorder()
	rig.router.ServeHTTP(rec1, req1)
	require.Equal(t, http.StatusCreated, rec1.Result().StatusCode)

	var res1 gen.ImportResult
	require.NoError(t, json.NewDecoder(rec1.Result().Body).Decode(&res1))
	assert.Equal(t, int64(1), res1.AccountId, "Automatic sniffing should resolve to Blu (account 1)")
	assert.Equal(t, 82, res1.TotalRows)
	assert.Equal(t, 82, res1.AddedRows, "First upload must report added_rows > 0")
	assert.Equal(t, 0, res1.SkippedRows, "First upload must report skipped_rows == 0")

	// Step 2: Second upload of identical statement
	req2 := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	rec2 := httptest.NewRecorder()
	rig.router.ServeHTTP(rec2, req2)
	require.Equal(t, http.StatusOK, rec2.Result().StatusCode, "Duplicate upload creates nothing, so it returns 200")

	var res2 gen.ImportResult
	require.NoError(t, json.NewDecoder(rec2.Result().Body).Decode(&res2))
	assert.Equal(t, res1.Id, res2.Id, "Duplicate upload should return identical import ID")
	assert.Equal(t, 0, res2.AddedRows, "Second upload must report added_rows == 0")
	assert.Equal(t, 82, res2.SkippedRows, "Second upload must report skipped_rows == total_rows")

	// Step 3: Account ID override verification
	// Fresh rig for account override testing
	overrideRig := setupTestRig(t)

	// A statement posted to an account of a different provider must be rejected
	mismatchReq := createMultipartRequest(t, "/api/imports", "file", "blu_override.csv", data, map[string]string{
		"account_id": "3",
	})
	mismatchRec := httptest.NewRecorder()
	overrideRig.router.ServeHTTP(mismatchRec, mismatchReq)
	require.Equal(t, http.StatusBadRequest, mismatchRec.Result().StatusCode)
	var mismatchBody gen.ErrorResponse
	require.NoError(t, json.NewDecoder(mismatchRec.Result().Body).Decode(&mismatchBody))
	assert.Equal(t, "account_mismatch", mismatchBody.Error)

	// Explicit matching account_id=1 (Blu) via form field is accepted
	overrideReq := createMultipartRequest(t, "/api/imports", "file", "blu_override.csv", data, map[string]string{
		"account_id": "1",
	})
	overrideRec := httptest.NewRecorder()
	overrideRig.router.ServeHTTP(overrideRec, overrideReq)
	require.Equal(t, http.StatusCreated, overrideRec.Result().StatusCode)

	var overrideRes gen.ImportResult
	require.NoError(t, json.NewDecoder(overrideRec.Result().Body).Decode(&overrideRes))
	assert.Equal(t, int64(1), overrideRes.AccountId)

	var dbAccountID int64
	require.NoError(t, overrideRig.store.DB().QueryRow("SELECT account_id FROM imports WHERE id = ?", overrideRes.Id).Scan(&dbAccountID))
	assert.Equal(t, int64(1), dbAccountID, "Import row in DB must store the account_id")

	// Step 4: Invalid Account ID handling
	t.Run("InvalidAccountID_String_HTTP400", func(t *testing.T) {
		req := createMultipartRequest(t, "/api/imports", "file", "blu.csv", data, map[string]string{
			"account_id": "not-a-number",
		})
		rec := httptest.NewRecorder()
		overrideRig.router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
	})

	t.Run("InvalidAccountID_Negative_HTTP400", func(t *testing.T) {
		req := createMultipartRequest(t, "/api/imports", "file", "blu.csv", data, map[string]string{
			"account_id": "-5",
		})
		rec := httptest.NewRecorder()
		overrideRig.router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
	})

	t.Run("NonExistentAccountID_FreshUpload_HTTP400", func(t *testing.T) {
		// Create a separate fresh rig so the statement file has not been imported yet
		freshRig := setupTestRig(t)
		req := createMultipartRequest(t, "/api/imports", "file", "blu.csv", data, map[string]string{
			"account_id": "999999",
		})
		rec := httptest.NewRecorder()
		freshRig.router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
		var errResp gen.ErrorResponse
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&errResp))
		assert.Equal(t, "bad_request", errResp.Error)
		require.NotNil(t, errResp.Message)
		assert.Contains(t, *errResp.Message, "failed to resolve account")
	})
}

// TestChallenger_UnimplementedRoutes_AdversarialMethods verifies 501 on all unimplemented routes
// and 404/405 on invalid paths and unsupported methods.
func TestChallenger_UnimplementedRoutes_AdversarialMethods(t *testing.T) {
	rig := setupTestRig(t)

	implementedWithValidParams := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30"},
		{http.MethodGet, "/api/not-counted?from=2026-09-01&to=2026-09-30"},
	}

	for _, tc := range implementedWithValidParams {
		t.Run(fmt.Sprintf("%s_%s", tc.method, tc.path), func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			rec := httptest.NewRecorder()
			rig.router.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		})
	}

	// Calling endpoints requiring query params without them should yield HTTP 400 Bad Request
	endpointsMissingRequiredParams := []string{
		"/api/breakdown",
		"/api/not-counted",
	}
	for _, path := range endpointsMissingRequiredParams {
		t.Run(fmt.Sprintf("MissingParams_%s", path), func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()
			rig.router.ServeHTTP(rec, req)
			assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
		})
	}

	t.Run("NonExistentRoute_HTTP404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/nonexistent_endpoint_12345", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusNotFound, rec.Result().StatusCode)
	})

	t.Run("MethodNotAllowed_HTTP405", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/api/imports", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusMethodNotAllowed, rec.Result().StatusCode)
	})
}

// Suppress unused import warning for io if needed
var _ io.Reader = (*bytes.Buffer)(nil)
