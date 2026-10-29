package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// TestChallenger_CompleteRouteCoverage verifies all 10 endpoints in OpenAPI 3 / ServerInterface
// as well as the /healthz operational endpoint.
func TestChallenger_CompleteRouteCoverage(t *testing.T) {
	rig := setupTestRig(t)

	// 1. POST /api/imports -> implemented (201 / 400 / 422)
	t.Run("POST /api/imports - Success (201)", func(t *testing.T) {
		csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
		data, err := os.ReadFile(csvPath)
		require.NoError(t, err)

		req := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", data, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusCreated, rec.Result().StatusCode)
	})

	t.Run("POST /api/imports - Bad Request on missing file (400)", func(t *testing.T) {
		req := createMultipartRequest(t, "/api/imports", "file", "empty.csv", []byte{}, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
	})

	t.Run("POST /api/imports - Unprocessable Entity on balance mismatch (422)", func(t *testing.T) {
		csvPath := filepath.Join(rig.rootDir, "testdata", "blu_sept_2026.csv")
		data, err := os.ReadFile(csvPath)
		require.NoError(t, err)

		// Corrupt line to break balance check
		lines := strings.Split(string(data), "\n")
		for i, line := range lines {
			if strings.Contains(line, "18727415.6") {
				lines[i] = strings.Replace(line, "18727415.6", "99999999.00", 1)
				break
			}
		}
		tampered := []byte(strings.Join(lines, "\n"))

		req := createMultipartRequest(t, "/api/imports", "file", "blu_corrupted.csv", tampered, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusUnprocessableEntity, rec.Result().StatusCode)
	})

	// 2. GET /api/imports -> implemented (200)
	t.Run("GET /api/imports - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Equal(t, "application/json", rec.Result().Header.Get("Content-Type"))
	})

	// 3. GET /api/accounts -> implemented (200)
	t.Run("GET /api/accounts - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/accounts", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Equal(t, "application/json", rec.Result().Header.Get("Content-Type"))
	})

	// 4. GET /api/categories -> implemented -> HTTP 200
	t.Run("GET /api/categories - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/categories", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
	})

	// 5. GET /api/rules -> implemented -> HTTP 200
	t.Run("GET /api/rules - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/rules", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
	})

	// 6. POST /api/rules -> invalid payload -> HTTP 400
	t.Run("POST /api/rules - Validation (400)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/rules", strings.NewReader(`{}`))
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
	})

	// 7. GET /api/transactions -> implemented -> HTTP 200
	t.Run("GET /api/transactions - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/transactions", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
	})

	// 8. PATCH /api/transactions/{id} -> implemented -> HTTP 200 / 404
	t.Run("PATCH /api/transactions/{id} - Implemented (200 / 404)", func(t *testing.T) {
		// Non-existent transaction -> 404
		reqNotFound := httptest.NewRequest(http.MethodPatch, "/api/transactions/999999", strings.NewReader(`{"category_id":1}`))
		reqNotFound.Header.Set("Content-Type", "application/json")
		recNotFound := httptest.NewRecorder()
		rig.router.ServeHTTP(recNotFound, reqNotFound)
		assert.Equal(t, http.StatusNotFound, recNotFound.Result().StatusCode)

		// Existing transaction 42 (imported in step 1) -> 200
		reqOk := httptest.NewRequest(http.MethodPatch, "/api/transactions/42", strings.NewReader(`{"category_id":1}`))
		reqOk.Header.Set("Content-Type", "application/json")
		recOk := httptest.NewRecorder()
		rig.router.ServeHTTP(recOk, reqOk)
		assert.Equal(t, http.StatusOK, recOk.Result().StatusCode)
	})

	// 9. GET /api/breakdown -> unimplemented -> HTTP 501
	t.Run("GET /api/breakdown - Unimplemented (501)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotImplemented, rec.Result().StatusCode)
	})

	// 10. GET /api/not-counted -> unimplemented -> HTTP 501
	t.Run("GET /api/not-counted - Unimplemented (501)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/not-counted?from=2026-09-01&to=2026-09-30", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotImplemented, rec.Result().StatusCode)
	})

	// 11. Operational endpoint /healthz -> HTTP 200 {"status":"ok"}
	t.Run("GET /healthz - Healthy (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Equal(t, "application/json", rec.Result().Header.Get("Content-Type"))

		var body httpapi.HealthResponse
		err := json.NewDecoder(rec.Result().Body).Decode(&body)
		require.NoError(t, err)
		assert.Equal(t, "ok", body.Status)
	})
}

// TestChallenger_ImportsQueryParamsBoundaries tests boundary and edge cases for GET /api/imports:
// - limit=0 or negative limit -> falls back to default 50
// - offset > total -> returns HTTP 200 with empty array [] (not null)
// - offset == total -> returns HTTP 200 with empty array []
// - slicing and pagination correctness across pages
func TestChallenger_ImportsQueryParamsBoundaries(t *testing.T) {
	rig := setupTestRig(t)
	ctx := context.Background()

	// Seed 5 synthetic imports
	const totalSeeded = 5
	for i := 1; i <= totalSeeded; i++ {
		_, err := rig.store.Queries().CreateImport(ctx, sqlc.CreateImportParams{
			AccountID:      1,
			FileHash:       fmt.Sprintf("hash_%04d", i),
			PeriodStart:    sql.NullString{String: "2026-09-01", Valid: true},
			PeriodEnd:      sql.NullString{String: "2026-09-30", Valid: true},
			OpeningBalance: int64(1000000 * i),
			ClosingBalance: int64(2000000 * i),
		})
		require.NoError(t, err)
	}

	t.Run("Default limits and offsets (unspecified)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var items []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&items))
		assert.Len(t, items, totalSeeded)
	})

	t.Run("limit=0 falls back to default 50", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports?limit=0", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var items []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&items))
		assert.Len(t, items, totalSeeded, "limit=0 should fall back to default limit 50, returning all 5 items")
	})

	t.Run("negative limit falls back to default 50", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports?limit=-10", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var items []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&items))
		assert.Len(t, items, totalSeeded, "negative limit should fall back to default limit 50")
	})

	t.Run("offset > total returns empty array [] (not null)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports?offset=100&limit=10", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		rawBody := strings.TrimSpace(rec.Body.String())
		assert.Equal(t, "[]", rawBody, "Body must serialize as [] and not null")

		var items []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&items))
		assert.Empty(t, items)
		assert.NotNil(t, items)
	})

	t.Run("offset == total returns empty array []", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/imports?offset=%d&limit=10", totalSeeded), nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		rawBody := strings.TrimSpace(rec.Body.String())
		assert.Equal(t, "[]", rawBody, "Body must serialize as [] and not null when offset == total")
	})

	t.Run("Pagination slicing across pages", func(t *testing.T) {
		// Page 1: limit=2, offset=0 -> items 0, 1
		req1 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=0", nil)
		rec1 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec1, req1)
		var page1 []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec1.Result().Body).Decode(&page1))
		assert.Len(t, page1, 2)

		// Page 2: limit=2, offset=2 -> items 2, 3
		req2 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=2", nil)
		rec2 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec2, req2)
		var page2 []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec2.Result().Body).Decode(&page2))
		assert.Len(t, page2, 2)

		// Page 3: limit=2, offset=4 -> item 4 (last item)
		req3 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=4", nil)
		rec3 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec3, req3)
		var page3 []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(rec3.Result().Body).Decode(&page3))
		assert.Len(t, page3, 1)

		// Ensure no item duplication across pages
		seenIDs := make(map[int64]bool)
		for _, item := range page1 {
			assert.False(t, seenIDs[item.Id], "Duplicate item ID across pages")
			seenIDs[item.Id] = true
		}
		for _, item := range page2 {
			assert.False(t, seenIDs[item.Id], "Duplicate item ID across pages")
			seenIDs[item.Id] = true
		}
		for _, item := range page3 {
			assert.False(t, seenIDs[item.Id], "Duplicate item ID across pages")
			seenIDs[item.Id] = true
		}
		assert.Len(t, seenIDs, totalSeeded)

		// Page with offset + limit exceeding total: offset=3, limit=10 -> items 3, 4
		reqExceed := httptest.NewRequest(http.MethodGet, "/api/imports?limit=10&offset=3", nil)
		recExceed := httptest.NewRecorder()
		rig.router.ServeHTTP(recExceed, reqExceed)
		var pageExceed []gen.ImportHistoryItem
		require.NoError(t, json.NewDecoder(recExceed.Result().Body).Decode(&pageExceed))
		assert.Len(t, pageExceed, 2, "Should return remaining 2 items when offset+limit > total")
	})
}

// TestChallenger_ConcurrencyStress launches 20 concurrent goroutines querying
// /api/accounts, /api/imports, and /healthz in a tight loop to stress test:
// - zero panics
// - zero connection pool timeouts
// - zero data races (when executed with -race)
func TestChallenger_ConcurrencyStress(t *testing.T) {
	rig := setupTestRig(t)
	ctx := context.Background()

	// Seed initial imports
	for i := 1; i <= 3; i++ {
		_, err := rig.store.Queries().CreateImport(ctx, sqlc.CreateImportParams{
			AccountID:      1,
			FileHash:       fmt.Sprintf("concurrency_hash_%04d", i),
			PeriodStart:    sql.NullString{String: "2026-09-01", Valid: true},
			PeriodEnd:      sql.NullString{String: "2026-09-30", Valid: true},
			OpeningBalance: 1000000,
			ClosingBalance: 2000000,
		})
		require.NoError(t, err)
	}

	const numWorkers = 20
	const iterationsPerWorker = 30

	var wg sync.WaitGroup
	errCh := make(chan error, numWorkers*iterationsPerWorker*3)

	for workerID := 0; workerID < numWorkers; workerID++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()

			for iter := 0; iter < iterationsPerWorker; iter++ {
				// 1. GET /api/accounts
				{
					req := httptest.NewRequest(http.MethodGet, "/api/accounts", nil)
					rec := httptest.NewRecorder()
					rig.router.ServeHTTP(rec, req)

					if rec.Result().StatusCode != http.StatusOK {
						errCh <- fmt.Errorf("worker %d iter %d /api/accounts failed: status %d", id, iter, rec.Result().StatusCode)
						return
					}
					var accts []gen.Account
					if err := json.NewDecoder(rec.Result().Body).Decode(&accts); err != nil {
						errCh <- fmt.Errorf("worker %d iter %d /api/accounts decode error: %w", id, iter, err)
						return
					}
					if len(accts) != 6 {
						errCh <- fmt.Errorf("worker %d iter %d /api/accounts unexpected len: %d", id, iter, len(accts))
						return
					}
				}

				// 2. GET /api/imports
				{
					req := httptest.NewRequest(http.MethodGet, "/api/imports?limit=10&offset=0", nil)
					rec := httptest.NewRecorder()
					rig.router.ServeHTTP(rec, req)

					if rec.Result().StatusCode != http.StatusOK {
						errCh <- fmt.Errorf("worker %d iter %d /api/imports failed: status %d", id, iter, rec.Result().StatusCode)
						return
					}
					var imps []gen.ImportHistoryItem
					if err := json.NewDecoder(rec.Result().Body).Decode(&imps); err != nil {
						errCh <- fmt.Errorf("worker %d iter %d /api/imports decode error: %w", id, iter, err)
						return
					}
					if len(imps) != 3 {
						errCh <- fmt.Errorf("worker %d iter %d /api/imports unexpected len: %d", id, iter, len(imps))
						return
					}
				}

				// 3. GET /healthz
				{
					req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
					rec := httptest.NewRecorder()
					rig.router.ServeHTTP(rec, req)

					if rec.Result().StatusCode != http.StatusOK {
						errCh <- fmt.Errorf("worker %d iter %d /healthz failed: status %d", id, iter, rec.Result().StatusCode)
						return
					}
					var health httpapi.HealthResponse
					if err := json.NewDecoder(rec.Result().Body).Decode(&health); err != nil {
						errCh <- fmt.Errorf("worker %d iter %d /healthz decode error: %w", id, iter, err)
						return
					}
					if health.Status != "ok" {
						errCh <- fmt.Errorf("worker %d iter %d /healthz unexpected status: %s", id, iter, health.Status)
						return
					}
				}
			}
		}(workerID)
	}

	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrency stress failure: %v", err)
	}
}
