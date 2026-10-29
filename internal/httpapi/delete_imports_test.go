package httpapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/report"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func setupDeleteTestRig(t *testing.T) (*store.Store, http.Handler, int64) {
	t.Helper()
	root := findProjectRoot(t)

	dbPath := filepath.Join(t.TempDir(), "delete_test.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	uploadsDir := t.TempDir()
	parsersDir := filepath.Join(root, "parsers")

	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(parsersDir),
	)

	// Ingest Blu statement
	bluPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	bluData, err := os.ReadFile(bluPath)
	require.NoError(t, err)
	res, err := ingestSvc.ImportBytes(context.Background(), 1, "blu_sept_2026.csv", bluData)
	require.NoError(t, err)
	require.NotNil(t, res)

	pipeline := enrich.NewPipeline(st, nil, []string{"JOHN DOE", "JOHN DOE"})
	require.NoError(t, pipeline.RecomputeAll(context.Background()))

	reportSvc := report.NewService(st)
	server := httpapi.NewServer(st, ingestSvc, nil,
		httpapi.WithEnrichPipeline(pipeline),
		httpapi.WithReportService(reportSvc),
	)
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Server: server,
	})

	return st, router, res.ImportID
}

func TestDeleteApiImportsId_Success(t *testing.T) {
	st, router, importID := setupDeleteTestRig(t)

	// Verify transactions exist before delete
	txs, err := st.Queries().ListTransactionsByImport(context.Background(), importID)
	require.NoError(t, err)
	assert.Greater(t, len(txs), 0)

	// 1. Delete single import
	req := httptest.NewRequest(http.MethodDelete, "/api/imports/1", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Result().StatusCode)

	var resp gen.DeleteImportResponse
	err = json.NewDecoder(rec.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, int64(1), resp.DeletedImportId)
	assert.Equal(t, len(txs), resp.DeletedTransactionsCount)

	// Verify transactions were deleted
	afterTxs, err := st.Queries().ListTransactionsByImport(context.Background(), importID)
	require.NoError(t, err)
	assert.Empty(t, afterTxs)

	// 2. Delete non-existent import returns 404
	req404 := httptest.NewRequest(http.MethodDelete, "/api/imports/9999", nil)
	rec404 := httptest.NewRecorder()
	router.ServeHTTP(rec404, req404)

	assert.Equal(t, http.StatusNotFound, rec404.Result().StatusCode)
}

func TestDeleteApiImports_DeleteAll_Success(t *testing.T) {
	st, router, _ := setupDeleteTestRig(t)

	// Verify imports and transactions exist
	impCount, err := st.Queries().CountImports(context.Background())
	require.NoError(t, err)
	assert.Greater(t, impCount, int64(0))

	txCount, err := st.Queries().CountAllTransactions(context.Background())
	require.NoError(t, err)
	assert.Greater(t, txCount, int64(0))

	// Delete all
	req := httptest.NewRequest(http.MethodDelete, "/api/imports", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Result().StatusCode)

	var resp gen.DeleteImportsResponse
	err = json.NewDecoder(rec.Body).Decode(&resp)
	require.NoError(t, err)
	assert.Equal(t, int(impCount), resp.DeletedImportsCount)
	assert.Equal(t, int(txCount), resp.DeletedTransactionsCount)

	// Verify database is cleared of transactions and imports
	afterImpCount, err := st.Queries().CountImports(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(0), afterImpCount)

	afterTxCount, err := st.Queries().CountAllTransactions(context.Background())
	require.NoError(t, err)
	assert.Equal(t, int64(0), afterTxCount)
}

