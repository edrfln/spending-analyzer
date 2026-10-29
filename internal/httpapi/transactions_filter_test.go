package httpapi_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
)

func importBluFixture(t *testing.T, rig *testRig) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv"))
	require.NoError(t, err)
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil))
	require.Equal(t, http.StatusCreated, rec.Code)
}

// The date filter must match the stored local date (same as the report
// queries), not the UTC-converted instant.
func TestGetApiTransactions_DateFilterUsesLocalDate(t *testing.T) {
	rig := setupTestRig(t)
	importBluFixture(t, rig)

	rows, err := rig.store.DB().Query(
		"SELECT SUBSTR(posted_at,1,10), COUNT(*) FROM transactions GROUP BY 1")
	require.NoError(t, err)
	counts := map[string]int{}
	for rows.Next() {
		var day string
		var n int
		require.NoError(t, rows.Scan(&day, &n))
		counts[day] = n
	}
	require.NoError(t, rows.Err())
	require.NoError(t, rows.Close()) // release the single DB connection before calling the API

	checked := 0
	for day, want := range counts {
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet,
			"/api/transactions?limit=500&from="+day+"&to="+day, nil))
		require.Equal(t, http.StatusOK, rec.Code)

		var resp gen.TransactionListResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
		assert.Len(t, resp.Items, want, "day %s", day)
		checked++
	}
	require.Greater(t, checked, 0)
}

func TestGetApiTransactions_UnknownCursor_HTTP400(t *testing.T) {
	rig := setupTestRig(t)
	importBluFixture(t, rig)

	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transactions?cursor=999999", nil))
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestGetApiTransactions_EmptyResultIsArray(t *testing.T) {
	rig := setupTestRig(t)

	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transactions?q=zzzznomatch", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Contains(t, rec.Body.String(), `"items":[]`)
}
