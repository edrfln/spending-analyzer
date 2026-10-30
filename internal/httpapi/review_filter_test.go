package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
)

func getTransactions(t *testing.T, rig *testRig, query string) []gen.TransactionWithEnrichment {
	t.Helper()
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transactions?limit=500&"+query, nil))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var resp gen.TransactionListResponse
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
	return resp.Items
}

// Uncategorized spending must be easy to find and recognise: the review filter lists
// it, and transactions carry a display name without reference numbers that search matches.
func TestGetApiTransactions_ReviewFilterAndDisplayName(t *testing.T) {
	rig := setupTestRig(t)
	importBluFixture(t, rig)

	spend := getTransactions(t, rig, "kind=spend")
	require.NotEmpty(t, spend)

	var damri *gen.TransactionWithEnrichment
	for i := range spend {
		require.NotNil(t, spend[i].DisplayName)
		require.NotNil(t, spend[i].RulePattern)
		if spend[i].RawDescription == "Pembayaran QRIS | DAMRI BANDARA | REF-DM002" {
			damri = &spend[i]
		}
	}
	require.NotNil(t, damri, "fixture row not found")
	assert.Equal(t, "Pembayaran QRIS · DAMRI BANDARA", *damri.DisplayName)
	assert.Equal(t, "DAMRI BANDARA", *damri.RulePattern)

	// Searching by the cleaned name finds every DAMRI trip, not just one.
	found := getTransactions(t, rig, "q="+url.QueryEscape(*damri.DisplayName))
	assert.GreaterOrEqual(t, len(found), 3)
	for _, tx := range found {
		assert.Equal(t, *damri.DisplayName, *tx.DisplayName)
	}

	// Move one transaction to Uncategorized; the review filter must list it.
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/categories", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var cats []gen.Category
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&cats))
	var uncatID int64
	for _, c := range cats {
		if c.Name == "Uncategorized" {
			uncatID = c.Id
		}
	}
	require.NotZero(t, uncatID)

	body, _ := json.Marshal(gen.UpdateTransactionRequest{CategoryId: &uncatID})
	rec = httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/api/transactions/%d", damri.Id), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rig.router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	review := getTransactions(t, rig, "kind=review")
	ids := map[int64]bool{}
	for _, tx := range review {
		ids[tx.Id] = true
		require.NotNil(t, tx.Enrichment)
		assert.Equal(t, "spend", *tx.Enrichment.Kind)
		if tx.Enrichment.CategoryName != nil {
			assert.Equal(t, "Uncategorized", *tx.Enrichment.CategoryName)
		}
	}
	assert.True(t, ids[damri.Id], "review filter should include the uncategorized transaction")
	assert.Less(t, len(review), len(spend), "review must only list uncategorized spending")
}
