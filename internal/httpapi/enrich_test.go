package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func TestEnrichmentEndpoints(t *testing.T) {
	root := findProjectRoot(t)
	dbPath := filepath.Join(t.TempDir(), "enrich_test.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	uploadsDir := t.TempDir()
	parsersDir := filepath.Join(root, "parsers")

	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(parsersDir),
	)

	pipeline := enrich.NewPipeline(st, nil, []string{"JOHN", "JOHN DOE"})
	server := httpapi.NewServer(st, ingestSvc, nil, httpapi.WithEnrichPipeline(pipeline))
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Server: server,
	})

	// Import Blu CSV first to populate transactions
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	csvData, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	importReq := createMultipartRequest(t, "/api/imports", "file", "blu_sept_2026.csv", csvData, nil)
	importRec := httptest.NewRecorder()
	router.ServeHTTP(importRec, importReq)
	require.Equal(t, http.StatusCreated, importRec.Result().StatusCode)

	// Recompute enrichment pipeline so transactions have classifications
	require.NoError(t, pipeline.RecomputeAll(context.Background()))

	// 1. GET /api/categories
	t.Run("GET /api/categories", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/categories", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var cats []gen.Category
		err := json.NewDecoder(rec.Body).Decode(&cats)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(cats), 10)

		names := make([]string, len(cats))
		for i, c := range cats {
			names[i] = c.Name
		}
		assert.Contains(t, names, "Food")
		assert.Contains(t, names, "Bills & utilities")
		assert.Contains(t, names, "Shopping")
		assert.Contains(t, names, "PayLater")
	})

	// 2. GET /api/rules & POST /api/rules
	t.Run("GET and POST /api/rules", func(t *testing.T) {
		// List existing rules
		req := httptest.NewRequest(http.MethodGet, "/api/rules", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var rules []gen.CategoryRule
		err := json.NewDecoder(rec.Body).Decode(&rules)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, len(rules), 14)

		initialCount := len(rules)

		// Create a new rule
		createPayload := map[string]interface{}{
			"pattern":     "STARBUCKS",
			"match_field": "raw_description",
			"category_id": 1, // Food & beverage
			"priority":    99,
		}
		body, _ := json.Marshal(createPayload)
		reqPost := httptest.NewRequest(http.MethodPost, "/api/rules", bytes.NewReader(body))
		reqPost.Header.Set("Content-Type", "application/json")
		recPost := httptest.NewRecorder()
		router.ServeHTTP(recPost, reqPost)

		assert.Equal(t, http.StatusCreated, recPost.Result().StatusCode)
		var created gen.CategoryRule
		err = json.NewDecoder(recPost.Body).Decode(&created)
		require.NoError(t, err)
		assert.Equal(t, "STARBUCKS", created.Pattern)
		assert.Equal(t, int64(1), *created.CategoryId)
		assert.Equal(t, 99, created.Priority)

		// Verify list now has +1 rule
		reqListAgain := httptest.NewRequest(http.MethodGet, "/api/rules", nil)
		recListAgain := httptest.NewRecorder()
		router.ServeHTTP(recListAgain, reqListAgain)
		var updatedRules []gen.CategoryRule
		_ = json.NewDecoder(recListAgain.Body).Decode(&updatedRules)
		assert.Equal(t, initialCount+1, len(updatedRules))

		// POST /api/rules invalid payload (missing pattern) -> 400
		badReq := httptest.NewRequest(http.MethodPost, "/api/rules", bytes.NewReader([]byte(`{"category_id":1}`)))
		badReq.Header.Set("Content-Type", "application/json")
		badRec := httptest.NewRecorder()
		router.ServeHTTP(badRec, badReq)
		assert.Equal(t, http.StatusBadRequest, badRec.Result().StatusCode)
	})

	// 3. GET /api/transactions
	t.Run("GET /api/transactions with filtering and pagination", func(t *testing.T) {
		// Default list
		req := httptest.NewRequest(http.MethodGet, "/api/transactions", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		var resp gen.TransactionListResponse
		err := json.NewDecoder(rec.Body).Decode(&resp)
		require.NoError(t, err)
		assert.Equal(t, 50, len(resp.Items)) // default limit is 50, 62 total imported
		assert.NotNil(t, resp.HasMore)
		assert.True(t, *resp.HasMore)
		assert.NotNil(t, resp.NextCursor)

		// With date filter
		reqDate := httptest.NewRequest(http.MethodGet, "/api/transactions?from=2026-09-01&to=2026-09-02", nil)
		recDate := httptest.NewRecorder()
		router.ServeHTTP(recDate, reqDate)
		assert.Equal(t, http.StatusOK, recDate.Result().StatusCode)
		var dateResp gen.TransactionListResponse
		_ = json.NewDecoder(recDate.Body).Decode(&dateResp)
		assert.Greater(t, len(dateResp.Items), 0)

		// With kind filter: spend
		reqKind := httptest.NewRequest(http.MethodGet, "/api/transactions?kind=spend", nil)
		recKind := httptest.NewRecorder()
		router.ServeHTTP(recKind, reqKind)
		assert.Equal(t, http.StatusOK, recKind.Result().StatusCode)
		var spendResp gen.TransactionListResponse
		_ = json.NewDecoder(recKind.Body).Decode(&spendResp)
		assert.Greater(t, len(spendResp.Items), 0)
		for _, it := range spendResp.Items {
			require.NotNil(t, it.Enrichment)
			require.NotNil(t, it.Enrichment.Kind)
			assert.Equal(t, "spend", *it.Enrichment.Kind)
		}

		// With search query: q=A&W
		reqSearch := httptest.NewRequest(http.MethodGet, "/api/transactions?q=A%26W", nil)
		recSearch := httptest.NewRecorder()
		router.ServeHTTP(recSearch, reqSearch)
		assert.Equal(t, http.StatusOK, recSearch.Result().StatusCode)
		var searchResp gen.TransactionListResponse
		_ = json.NewDecoder(recSearch.Body).Decode(&searchResp)
		assert.Equal(t, 8, len(searchResp.Items))
	})

	// 4. PATCH /api/transactions/{id}
	t.Run("PATCH /api/transactions/{id} override and save_rule", func(t *testing.T) {
		// Pick the first transaction
		reqList := httptest.NewRequest(http.MethodGet, "/api/transactions?limit=1", nil)
		recList := httptest.NewRecorder()
		router.ServeHTTP(recList, reqList)
		var listResp gen.TransactionListResponse
		require.NoError(t, json.NewDecoder(recList.Body).Decode(&listResp))
		require.NotEmpty(t, listResp.Items)

		targetTx := listResp.Items[0]
		txID := targetTx.Id

		// Patch to Category 3 (Shopping), merchant "Special Merchant", is_one_off = true, save_rule = true
		catID := int64(3)
		merchName := "Special Merchant"
		isOneOff := true
		saveRule := true
		patchPayload := gen.UpdateTransactionRequest{
			CategoryId:   &catID,
			MerchantName: &merchName,
			IsOneOff:     &isOneOff,
			SaveRule:     &saveRule,
		}
		pBody, _ := json.Marshal(patchPayload)
		reqPatch := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/transactions/%d", txID), bytes.NewReader(pBody))
		reqPatch.Header.Set("Content-Type", "application/json")
		recPatch := httptest.NewRecorder()
		router.ServeHTTP(recPatch, reqPatch)

		assert.Equal(t, http.StatusOK, recPatch.Result().StatusCode)
		var patched gen.TransactionWithEnrichment
		err := json.NewDecoder(recPatch.Body).Decode(&patched)
		require.NoError(t, err)

		require.NotNil(t, patched.Enrichment)
		assert.Equal(t, &catID, patched.Enrichment.CategoryId)
		assert.Equal(t, &merchName, patched.Enrichment.MerchantName)
		assert.True(t, *patched.Enrichment.IsManual)
		assert.True(t, *patched.Enrichment.IsOneOff)

		// Verify rule was saved
		reqRules := httptest.NewRequest(http.MethodGet, "/api/rules", nil)
		recRules := httptest.NewRecorder()
		router.ServeHTTP(recRules, reqRules)
		var rules []gen.CategoryRule
		_ = json.NewDecoder(recRules.Body).Decode(&rules)
		// The rule matches the advertised rule_pattern (merchant part, no reference
		// numbers), which must be a substring of the description so it matches at all.
		require.NotNil(t, targetTx.RulePattern)
		wantPattern := *targetTx.RulePattern
		assert.Contains(t, strings.ToLower(targetTx.RawDescription), strings.ToLower(wantPattern))
		found := false
		for _, r := range rules {
			if r.Pattern == wantPattern {
				found = true
				break
			}
		}
		assert.True(t, found, "expected rule with pattern %q to be created via save_rule", wantPattern)
	})
}
