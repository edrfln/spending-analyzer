package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

type testRig struct {
	router     *chi.Mux
	store      *store.Store
	ingestSvc  *ingest.Service
	uploadsDir string
	rootDir    string
}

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

func setupTestRig(t *testing.T) *testRig {
	t.Helper()
	root := findProjectRoot(t)

	dbPath := filepath.Join(t.TempDir(), "test_api.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	uploadsDir := t.TempDir()
	parsersDir := filepath.Join(root, "parsers")

	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(parsersDir),
	)

	server := httpapi.NewServer(st, ingestSvc, nil)
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Logger: nil, // Silent logger for clean test output
		Server: server,
	})

	return &testRig{
		router:     router,
		store:      st,
		ingestSvc:  ingestSvc,
		uploadsDir: uploadsDir,
		rootDir:    root,
	}
}

func createMultipartRequest(t *testing.T, targetURL, fieldName, filename string, content []byte, extraFields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)

	part, err := writer.CreateFormFile(fieldName, filename)
	require.NoError(t, err)
	_, err = part.Write(content)
	require.NoError(t, err)

	for k, v := range extraFields {
		err = writer.WriteField(k, v)
		require.NoError(t, err)
	}

	err = writer.Close()
	require.NoError(t, err)

	req := httptest.NewRequest(http.MethodPost, targetURL, &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req
}

func TestPostApiImports_BluCSV_Success(t *testing.T) {
	rig := setupTestRig(t)
	csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	req := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	rec := httptest.NewRecorder()

	rig.router.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusCreated, res.StatusCode)
	assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

	var result gen.ImportResult
	err = json.NewDecoder(res.Body).Decode(&result)
	require.NoError(t, err)

	assert.Equal(t, "blu", result.Provider)
	assert.Equal(t, int64(1), result.AccountId)
	assert.Equal(t, 82, result.TotalRows)
	assert.Equal(t, 82, result.AddedRows)
	assert.Equal(t, 0, result.SkippedRows)
	assert.NotEmpty(t, result.FileHash)

	// File saved in uploads directory
	uploadFile := filepath.Join(rig.uploadsDir, result.FileHash)
	assert.FileExists(t, uploadFile)

	// Database verification
	var impCount, txCount int
	require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
	require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 1, impCount)
	assert.Equal(t, 82, txCount)
}

func TestPostApiImports_Idempotent_Success(t *testing.T) {
	rig := setupTestRig(t)
	csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	// 1. First upload
	req1 := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	rec1 := httptest.NewRecorder()
	rig.router.ServeHTTP(rec1, req1)
	require.Equal(t, http.StatusCreated, rec1.Result().StatusCode)

	var res1 gen.ImportResult
	require.NoError(t, json.NewDecoder(rec1.Result().Body).Decode(&res1))
	assert.Equal(t, 82, res1.AddedRows)
	assert.Equal(t, 0, res1.SkippedRows)

	// 2. Second upload (exact duplicate statement)
	req2 := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	rec2 := httptest.NewRecorder()
	rig.router.ServeHTTP(rec2, req2)
	require.Equal(t, http.StatusCreated, rec2.Result().StatusCode)

	var res2 gen.ImportResult
	require.NoError(t, json.NewDecoder(rec2.Result().Body).Decode(&res2))
	assert.Equal(t, res1.Id, res2.Id, "Re-import should return same import ID")
	assert.Equal(t, 0, res2.AddedRows, "Re-import should report 0 added rows")
	assert.Equal(t, 82, res2.SkippedRows, "Re-import should report 82 skipped rows")

	// Verify database has only 1 import and 82 transactions
	var impCount, txCount int
	require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
	require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
	assert.Equal(t, 1, impCount)
	assert.Equal(t, 82, txCount)
}

func TestPostApiImports_JagoPDF_Success(t *testing.T) {
	rig := setupTestRig(t)
	pdfPath := filepath.Join(rig.rootDir, "parsers", "tests", "golden", "jago_sample.pdf")
	data, err := os.ReadFile(pdfPath)
	require.NoError(t, err)

	req := createMultipartRequest(t, "/api/imports", "file", "jago_sample.pdf", data, nil)
	rec := httptest.NewRecorder()

	rig.router.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusCreated, res.StatusCode)
	var result gen.ImportResult
	err = json.NewDecoder(res.Body).Decode(&result)
	require.NoError(t, err)

	assert.Equal(t, "jago", result.Provider)
	assert.Equal(t, int64(2), result.AccountId)
	assert.Equal(t, 4, result.TotalRows)
	assert.Equal(t, 4, result.AddedRows)
	assert.Equal(t, 0, result.SkippedRows)
}

func TestPostApiImports_TamperedBalance_HTTP422(t *testing.T) {
	t.Run("Tampered_BluCSV", func(t *testing.T) {
		rig := setupTestRig(t)
		csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
		data, err := os.ReadFile(csvPath)
		require.NoError(t, err)

		// Tamper amount on transaction row 10
		lines := strings.Split(string(data), "\n")
		targetRow := 10
		currentTxnRow := 0
		for i, line := range lines {
			if len(line) >= 10 && line[2] == '/' && line[5] == '/' {
				currentTxnRow++
				if currentTxnRow == targetRow {
					parts := strings.Split(line, ",")
					parts[2] = "-99999999" // corrupted amount
					lines[i] = strings.Join(parts, ",")
					break
				}
			}
		}
		tamperedData := []byte(strings.Join(lines, "\n"))

		req := createMultipartRequest(t, "/api/imports", "file", "blu_tampered.csv", tamperedData, nil)
		rec := httptest.NewRecorder()

		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		// 1. Assert HTTP 422 Unprocessable Entity
		assert.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)
		assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

		var balErr gen.BalanceMismatchError
		err = json.NewDecoder(res.Body).Decode(&balErr)
		require.NoError(t, err)

		assert.Equal(t, "balance_mismatch", balErr.Error)
		assert.Equal(t, 1, balErr.Page)
		assert.Equal(t, targetRow, balErr.Row)
		assert.NotEqual(t, balErr.ExpectedBalance, balErr.ActualBalance)
		assert.NotEmpty(t, balErr.Message)

		// 2. Strict Zero-Write Guarantee Verification
		var impCount, txCount int
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount, "Database imports must remain 0 on balance check failure")
		assert.Equal(t, 0, txCount, "Database transactions must remain 0 on balance check failure")

		files, err := os.ReadDir(rig.uploadsDir)
		require.NoError(t, err)
		assert.Empty(t, files, "Uploads directory must remain empty on balance check failure")
	})

	t.Run("Tampered_JagoPDF", func(t *testing.T) {
		rig := setupTestRig(t)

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

		cmd := exec.Command("uv", "run", "--directory", filepath.Join(rig.rootDir, "parsers"), "python", "-c", pyScript)
		out, err := cmd.CombinedOutput()
		require.NoError(t, err, "generating tampered PDF: %s", string(out))

		tamperedData, err := os.ReadFile(tamperedPDF)
		require.NoError(t, err)

		req := createMultipartRequest(t, "/api/imports", "file", "jago_tampered.pdf", tamperedData, nil)
		rec := httptest.NewRecorder()

		rig.router.ServeHTTP(rec, req)

		res := rec.Result()
		defer res.Body.Close()

		assert.Equal(t, http.StatusUnprocessableEntity, res.StatusCode)

		var balErr gen.BalanceMismatchError
		err = json.NewDecoder(res.Body).Decode(&balErr)
		require.NoError(t, err)

		assert.Equal(t, "balance_mismatch", balErr.Error)
		assert.Equal(t, 1, balErr.Page)
		assert.Equal(t, 2, balErr.Row)

		var impCount, txCount int
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM imports").Scan(&impCount))
		require.NoError(t, rig.store.DB().QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount))
		assert.Equal(t, 0, impCount)
		assert.Equal(t, 0, txCount)

		files, err := os.ReadDir(rig.uploadsDir)
		require.NoError(t, err)
		assert.Empty(t, files)
	})
}

func TestPostApiImports_EmptyFile_HTTP400(t *testing.T) {
	rig := setupTestRig(t)

	req := createMultipartRequest(t, "/api/imports", "file", "empty.csv", []byte{}, nil)
	rec := httptest.NewRecorder()

	rig.router.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusBadRequest, res.StatusCode)
	assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

	var errResp gen.ErrorResponse
	err := json.NewDecoder(res.Body).Decode(&errResp)
	require.NoError(t, err)
	assert.Equal(t, "bad_request", errResp.Error)
}

func TestPostApiImports_UnsupportedFormat_HTTP400(t *testing.T) {
	rig := setupTestRig(t)
	junkData := []byte("Unsupported random plain text file content.")

	req := createMultipartRequest(t, "/api/imports", "file", "test.txt", junkData, nil)
	rec := httptest.NewRecorder()

	rig.router.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusBadRequest, res.StatusCode)
	assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

	var errResp gen.ErrorResponse
	err := json.NewDecoder(res.Body).Decode(&errResp)
	require.NoError(t, err)
	assert.NotEmpty(t, errResp.Error)
}

func TestGetApiImports_Success(t *testing.T) {
	rig := setupTestRig(t)

	// Ingest statement to have history
	csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	postReq := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	postRec := httptest.NewRecorder()
	rig.router.ServeHTTP(postRec, postReq)
	require.Equal(t, http.StatusCreated, postRec.Result().StatusCode)

	// GET /api/imports
	getReq := httptest.NewRequest(http.MethodGet, "/api/imports?limit=10&offset=0", nil)
	getRec := httptest.NewRecorder()

	rig.router.ServeHTTP(getRec, getReq)

	res := getRec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

	var history []gen.ImportHistoryItem
	err = json.NewDecoder(res.Body).Decode(&history)
	require.NoError(t, err)

	require.Len(t, history, 1)
	assert.Equal(t, int64(1), history[0].AccountId)
	assert.NotEmpty(t, history[0].FileHash)
	assert.False(t, history[0].ImportedAt.IsZero())
	require.NotNil(t, history[0].AccountName)
	assert.Equal(t, "Blu (BCA Digital)", *history[0].AccountName)
	require.NotNil(t, history[0].Provider)
	assert.Equal(t, "blu", *history[0].Provider)
	require.NotNil(t, history[0].TotalRows)
	assert.Equal(t, 82, *history[0].TotalRows)
}

func TestGetApiAccounts_Success(t *testing.T) {
	rig := setupTestRig(t)

	// Ingest Blu statement so Blu has LastImportedAt
	csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	postReq := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
	postRec := httptest.NewRecorder()
	rig.router.ServeHTTP(postRec, postReq)
	require.Equal(t, http.StatusCreated, postRec.Result().StatusCode)

	// GET /api/accounts
	getReq := httptest.NewRequest(http.MethodGet, "/api/accounts", nil)
	getRec := httptest.NewRecorder()

	rig.router.ServeHTTP(getRec, getReq)

	res := getRec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Contains(t, res.Header.Get("Content-Type"), "application/json")

	var accounts []gen.Account
	err = json.NewDecoder(res.Body).Decode(&accounts)
	require.NoError(t, err)

	// 6 seeded accounts
	assert.Len(t, accounts, 6)

	// Verify tracked flag and providers
	trackedMap := make(map[gen.AccountProvider]bool)
	for _, acc := range accounts {
		trackedMap[acc.Provider] = acc.Tracked
	}

	assert.True(t, trackedMap[gen.Blu], "Blu should be tracked")
	assert.True(t, trackedMap[gen.Jago], "Jago should be tracked")
	assert.True(t, trackedMap[gen.Seabank], "SeaBank should be tracked")
	assert.True(t, trackedMap[gen.Gopay], "GoPay should be tracked")
	assert.False(t, trackedMap[gen.Saqu], "Saqu should NOT be tracked")
	assert.False(t, trackedMap[gen.Bca], "BCA should NOT be tracked")

	// Find Blu and Jago accounts
	var bluAcct, jagoAcct *gen.Account
	for i := range accounts {
		if accounts[i].Provider == gen.Blu {
			bluAcct = &accounts[i]
		}
		if accounts[i].Provider == gen.Jago {
			jagoAcct = &accounts[i]
		}
	}

	require.NotNil(t, bluAcct)
	assert.NotNil(t, bluAcct.LastImportedAt, "Blu should have non-nil LastImportedAt")

	require.NotNil(t, jagoAcct)
	assert.Nil(t, jagoAcct.LastImportedAt, "Jago should have nil LastImportedAt before any import")
}

func TestUnimplementedEndpoints_HTTP501(t *testing.T) {
	rig := setupTestRig(t)

	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/categories"},
		{http.MethodGet, "/api/rules"},
		{http.MethodPost, "/api/rules"},
		{http.MethodGet, "/api/transactions"},
		{http.MethodPatch, "/api/transactions/1"},
		{http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30"},
		{http.MethodGet, "/api/not-counted?from=2026-09-01&to=2026-09-30"},
	}

	for _, ep := range endpoints {
		t.Run(fmt.Sprintf("%s %s", ep.method, ep.path), func(t *testing.T) {
			req := httptest.NewRequest(ep.method, ep.path, nil)
			rec := httptest.NewRecorder()

			rig.router.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusNotImplemented, rec.Result().StatusCode)
		})
	}
}

func TestHealthz(t *testing.T) {
	rig := setupTestRig(t)

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()

	rig.router.ServeHTTP(rec, req)

	res := rec.Result()
	defer res.Body.Close()

	assert.Equal(t, http.StatusOK, res.StatusCode)
	assert.Equal(t, "application/json", res.Header.Get("Content-Type"))

	var health httpapi.HealthResponse
	err := json.NewDecoder(res.Body).Decode(&health)
	require.NoError(t, err)
	assert.Equal(t, "ok", health.Status)
}
