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

	// 9. GET /api/breakdown -> implemented -> HTTP 200
	t.Run("GET /api/breakdown - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/breakdown?from=2026-09-01&to=2026-09-30", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
	})

	// 10. GET /api/not-counted -> implemented -> HTTP 200
	t.Run("GET /api/not-counted - Implemented (200)", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/not-counted?from=2026-09-01&to=2026-09-30", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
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
// - limit=0 or negative limit -> 400 Bad Request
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
		var list gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&list))
		assert.Len(t, list.Items, totalSeeded)
		assert.Equal(t, totalSeeded, list.Total)
	})

	for _, query := range []string{"limit=0", "limit=-10", "limit=1001", "offset=-1"} {
		t.Run(query+" is rejected", func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/imports?"+query, nil)
			rec := httptest.NewRecorder()
			rig.router.ServeHTTP(rec, req)

			assert.Equal(t, http.StatusBadRequest, rec.Result().StatusCode)
		})
	}

	t.Run("offset > total returns empty items [] (not null) and the real total", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/imports?offset=100&limit=10", nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Body.String(), `"items":[]`, "items must serialize as [] and not null")

		var list gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&list))
		assert.Empty(t, list.Items)
		assert.NotNil(t, list.Items)
		assert.Equal(t, totalSeeded, list.Total)
	})

	t.Run("offset == total returns empty items []", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/imports?offset=%d&limit=10", totalSeeded), nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Body.String(), `"items":[]`, "items must serialize as [] and not null when offset == total")
	})

	t.Run("Pagination slicing across pages", func(t *testing.T) {
		// Page 1: limit=2, offset=0 -> items 0, 1
		req1 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=0", nil)
		rec1 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec1, req1)
		var page1Resp gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec1.Result().Body).Decode(&page1Resp))
		page1 := page1Resp.Items
		assert.Len(t, page1, 2)

		// Page 2: limit=2, offset=2 -> items 2, 3
		req2 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=2", nil)
		rec2 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec2, req2)
		var page2Resp gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec2.Result().Body).Decode(&page2Resp))
		page2 := page2Resp.Items
		assert.Len(t, page2, 2)

		// Page 3: limit=2, offset=4 -> item 4 (last item)
		req3 := httptest.NewRequest(http.MethodGet, "/api/imports?limit=2&offset=4", nil)
		rec3 := httptest.NewRecorder()
		rig.router.ServeHTTP(rec3, req3)
		var page3Resp gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec3.Result().Body).Decode(&page3Resp))
		page3 := page3Resp.Items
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
		var pageExceedResp gen.ImportListResponse
		require.NoError(t, json.NewDecoder(recExceed.Result().Body).Decode(&pageExceedResp))
		pageExceed := pageExceedResp.Items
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
					var impList gen.ImportListResponse
					if err := json.NewDecoder(rec.Result().Body).Decode(&impList); err != nil {
						errCh <- fmt.Errorf("worker %d iter %d /api/imports decode error: %w", id, iter, err)
						return
					}
					if len(impList.Items) != 3 {
						errCh <- fmt.Errorf("worker %d iter %d /api/imports unexpected len: %d", id, iter, len(impList.Items))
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

// TestImportsListPastDefaultPageSize guards the history cap: with more imports than one
// default page, the first page is full and total still reports every import, so clients
// can page through the rest and show an accurate count.
func TestImportsListPastDefaultPageSize(t *testing.T) {
	rig := setupTestRig(t)
	ctx := context.Background()

	const totalSeeded = 120
	for i := 1; i <= totalSeeded; i++ {
		_, err := rig.store.Queries().CreateImport(ctx, sqlc.CreateImportParams{
			AccountID:      1,
			FileHash:       fmt.Sprintf("bulk_hash_%04d", i),
			PeriodStart:    sql.NullString{String: "2025-01-01", Valid: true},
			PeriodEnd:      sql.NullString{String: "2025-01-31", Valid: true},
			OpeningBalance: int64(1000 * i),
			ClosingBalance: int64(2000 * i),
		})
		require.NoError(t, err)
	}

	get := func(query string) gen.ImportListResponse {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/imports"+query, nil)
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var list gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec.Result().Body).Decode(&list))
		return list
	}

	first := get("")
	assert.Len(t, first.Items, 50)
	assert.Equal(t, totalSeeded, first.Total)

	tail := get("?limit=50&offset=100")
	assert.Len(t, tail.Items, 20)
	assert.Equal(t, totalSeeded, tail.Total)

	seen := map[int64]bool{}
	for _, off := range []string{"0", "50", "100"} {
		for _, it := range get("?limit=50&offset=" + off).Items {
			assert.False(t, seen[it.Id], "duplicate import across pages")
			seen[it.Id] = true
		}
	}
	assert.Len(t, seen, totalSeeded)
}

// TestImportsListAccountFilterAndSort covers the per-account history page: filtering by
// account (with that account's own total) and ordering by statement period either way.
func TestImportsListAccountFilterAndSort(t *testing.T) {
	rig := setupTestRig(t)
	ctx := context.Background()

	// Imported out of period order on purpose; account 1 gets 3 statements, account 2 gets 2.
	seed := []struct {
		account int64
		end     string
	}{
		{1, "2026-03-31"}, {2, "2026-01-31"}, {1, "2026-01-31"}, {2, "2026-02-28"}, {1, "2026-02-28"},
	}
	for i, sd := range seed {
		_, err := rig.store.Queries().CreateImport(ctx, sqlc.CreateImportParams{
			AccountID:      sd.account,
			FileHash:       fmt.Sprintf("filter_hash_%d", i),
			PeriodStart:    sql.NullString{String: sd.end[:8] + "01", Valid: true},
			PeriodEnd:      sql.NullString{String: sd.end, Valid: true},
			OpeningBalance: int64(i),
			ClosingBalance: int64(i + 1),
		})
		require.NoError(t, err)
	}

	get := func(query string) (*httptest.ResponseRecorder, gen.ImportListResponse) {
		t.Helper()
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/imports"+query, nil))
		var list gen.ImportListResponse
		if rec.Code == http.StatusOK {
			require.NoError(t, json.NewDecoder(rec.Body).Decode(&list))
		}
		return rec, list
	}
	ends := func(l gen.ImportListResponse) []string {
		out := make([]string, 0, len(l.Items))
		for _, it := range l.Items {
			out = append(out, it.PeriodEnd.Format("2006-01-02"))
		}
		return out
	}

	_, acct1 := get("?account_id=1")
	assert.Equal(t, 3, acct1.Total)
	assert.Len(t, acct1.Items, 3)
	for _, it := range acct1.Items {
		assert.Equal(t, int64(1), it.AccountId)
	}

	_, acct2 := get("?account_id=2&limit=1")
	assert.Equal(t, 2, acct2.Total, "total counts the account, not the page")
	assert.Len(t, acct2.Items, 1)

	_, none := get("?account_id=4")
	assert.Equal(t, 0, none.Total)
	assert.NotNil(t, none.Items)
	assert.Empty(t, none.Items)

	_, desc := get("?sort=period_desc")
	assert.Equal(t, []string{"2026-03-31", "2026-02-28", "2026-02-28", "2026-01-31", "2026-01-31"}, ends(desc))

	_, asc := get("?sort=period_asc")
	assert.Equal(t, []string{"2026-01-31", "2026-01-31", "2026-02-28", "2026-02-28", "2026-03-31"}, ends(asc))

	_, ascAcct1 := get("?account_id=1&sort=period_asc&limit=2&offset=1")
	assert.Equal(t, []string{"2026-02-28", "2026-03-31"}, ends(ascAcct1))
	assert.Equal(t, 3, ascAcct1.Total)

	for _, q := range []string{"?sort=bogus", "?account_id=0", "?account_id=-3"} {
		rec, _ := get(q)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}
