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

func setupBreakdownTestRig(t *testing.T) (*store.Store, http.Handler) {
	t.Helper()
	root := findProjectRoot(t)

	dbPath := filepath.Join(t.TempDir(), "breakdown_test.db")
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
	_, err = ingestSvc.ImportBytes(context.Background(), 1, "blu_sept_2026.csv", bluData)
	require.NoError(t, err)

	// Run enrichment pipeline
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

	return st, router
}

func TestHTTP_GetApiBreakdown_Success(t *testing.T) {
	_, router := setupBreakdownTestRig(t)

	req := httptest.NewRequest(http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30&level=cat", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Result().StatusCode)

	var resp gen.BreakdownResponse
	err := json.NewDecoder(rec.Body).Decode(&resp)
	require.NoError(t, err)

	assert.Greater(t, resp.TotalSpend, int64(0))
	assert.Greater(t, resp.TransactionCount, 0)
	assert.NotEmpty(t, resp.Groups)
	assert.Greater(t, resp.NotCountedTotal, int64(0))

	// Verify group fields
	for _, g := range resp.Groups {
		assert.NotEmpty(t, g.Key)
		assert.NotEmpty(t, g.CategoryName)
		assert.NotEmpty(t, g.CategoryColor)
		assert.Greater(t, g.AmountMinor, int64(0))
		assert.Greater(t, g.SharePercentage, float64(0))
		assert.Greater(t, g.TransactionCount, 0)
	}
}

func TestHTTP_GetApiBreakdown_DrillDown_And_Options(t *testing.T) {
	_, router := setupBreakdownTestRig(t)

	// Drill down into Food category
	req := httptest.NewRequest(http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30&path=cat:Food&compare=true&include_oneoffs=true", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Result().StatusCode)

	var resp gen.BreakdownResponse
	err := json.NewDecoder(rec.Body).Decode(&resp)
	require.NoError(t, err)

	assert.NotEmpty(t, resp.Groups)
	assert.NotNil(t, resp.PreviousTotalSpend)
	for _, g := range resp.Groups {
		assert.NotNil(t, g.DeltaAmountMinor)
	}
}

func TestHTTP_GetApiBreakdown_ValidationErrors(t *testing.T) {
	_, router := setupBreakdownTestRig(t)

	// 1. Missing required parameters
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/breakdown", nil)
	recMissing := httptest.NewRecorder()
	router.ServeHTTP(recMissing, reqMissing)
	assert.Equal(t, http.StatusBadRequest, recMissing.Result().StatusCode)

	// 2. from > to invalid range
	reqInvalidRange := httptest.NewRequest(http.MethodGet, "/api/breakdown?from=2026-09-30&to=2026-09-01", nil)
	recInvalidRange := httptest.NewRecorder()
	router.ServeHTTP(recInvalidRange, reqInvalidRange)
	assert.Equal(t, http.StatusBadRequest, recInvalidRange.Result().StatusCode)
}

func TestHTTP_GetApiNotCounted_Success(t *testing.T) {
	_, router := setupBreakdownTestRig(t)

	req := httptest.NewRequest(http.MethodGet, "/api/not-counted?from=2026-09-01&to=2026-09-30", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Result().StatusCode)

	var resp gen.NotCountedResponse
	err := json.NewDecoder(rec.Body).Decode(&resp)
	require.NoError(t, err)

	assert.Greater(t, resp.TotalMinor, int64(0))
	assert.NotEmpty(t, resp.Items)

	var sum int64
	for _, item := range resp.Items {
		assert.NotEmpty(t, item.Title)
		assert.NotEmpty(t, item.Kind)
		assert.Greater(t, item.AmountMinor, int64(0))
		assert.Greater(t, item.Count, 0)
		sum += item.AmountMinor
	}
	assert.Equal(t, resp.TotalMinor, sum)
}

func TestHTTP_GetApiNotCounted_ValidationErrors(t *testing.T) {
	_, router := setupBreakdownTestRig(t)

	// 1. Missing required parameters
	reqMissing := httptest.NewRequest(http.MethodGet, "/api/not-counted", nil)
	recMissing := httptest.NewRecorder()
	router.ServeHTTP(recMissing, reqMissing)
	assert.Equal(t, http.StatusBadRequest, recMissing.Result().StatusCode)

	// 2. from > to invalid range
	reqInvalidRange := httptest.NewRequest(http.MethodGet, "/api/not-counted?from=2026-09-30&to=2026-09-01", nil)
	recInvalidRange := httptest.NewRecorder()
	router.ServeHTTP(recInvalidRange, reqInvalidRange)
	assert.Equal(t, http.StatusBadRequest, recInvalidRange.Result().StatusCode)
}

