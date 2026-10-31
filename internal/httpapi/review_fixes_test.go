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

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
)

// partialBluStatement returns the first rows of the Blu sample as a valid
// statement of its own, overlapping the full sample.
func partialBluStatement(t *testing.T, dataLines int) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(findProjectRoot(t), "testdata", "blu_sept_2026.csv"))
	require.NoError(t, err)

	lines := strings.Split(string(data), "\n")
	const headerLines = 5
	kept := lines[:headerLines+dataLines]
	last := strings.Split(strings.TrimSpace(kept[len(kept)-1]), ",")
	closing := last[len(last)-1]

	var buf bytes.Buffer
	buf.WriteString(strings.Join(kept, "\n"))
	buf.WriteString("\n,,,,\nSaldo Awal / Initial Balance,:,10000000,,\n")
	fmt.Fprintf(&buf, "Saldo Akhir / Ending Balance,:,%s,,\n", closing)
	return buf.Bytes()
}

func doJSON(t *testing.T, router http.Handler, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		b, err := json.Marshal(body)
		require.NoError(t, err)
		reader = bytes.NewReader(b)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, target, reader)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestDeleteImport_KeepsRowsCoveredByOverlappingImport(t *testing.T) {
	ctx := context.Background()
	partial := partialBluStatement(t, 25)

	uploadPartial := func(t *testing.T, router http.Handler) gen.ImportResult {
		req := createMultipartRequest(t, "/api/imports", "file", "blu_partial.csv", partial, nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
		var res gen.ImportResult
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&res))
		require.Equal(t, 0, res.AddedRows, "all partial rows already exist")
		require.Equal(t, 25, res.SkippedRows)
		return res
	}

	t.Run("deleting the import that owns the rows", func(t *testing.T) {
		st, router, fullID := setupDeleteTestRig(t)
		uploadPartial(t, router)

		rec := doJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/imports/%d", fullID), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp gen.DeleteImportResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
		assert.Equal(t, 57, resp.DeletedTransactionsCount)

		count, err := st.Queries().CountAllTransactions(ctx)
		require.NoError(t, err)
		assert.Equal(t, int64(25), count, "rows the partial import contains must survive")
	})

	t.Run("deleting the overlapping import", func(t *testing.T) {
		st, router, _ := setupDeleteTestRig(t)
		partialRes := uploadPartial(t, router)

		rec := doJSON(t, router, http.MethodDelete, fmt.Sprintf("/api/imports/%d", partialRes.Id), nil)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
		var resp gen.DeleteImportResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&resp))
		assert.Equal(t, 0, resp.DeletedTransactionsCount)

		count, err := st.Queries().CountAllTransactions(ctx)
		require.NoError(t, err)
		assert.Equal(t, int64(82), count)
	})

	t.Run("import list reports rows each statement contains", func(t *testing.T) {
		_, router, _ := setupDeleteTestRig(t)
		uploadPartial(t, router)

		rec := doJSON(t, router, http.MethodGet, "/api/imports", nil)
		require.Equal(t, http.StatusOK, rec.Code)
		var list gen.ImportListResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&list))
		items := list.Items
		require.Len(t, items, 2)
		rows := map[int]bool{}
		for _, it := range items {
			require.NotNil(t, it.TotalRows)
			rows[*it.TotalRows] = true
		}
		assert.Equal(t, map[int]bool{82: true, 25: true}, rows)
	})
}

func TestPatchTransaction_RejectsInvalidInput(t *testing.T) {
	_, router, _ := setupDeleteTestRig(t)

	cases := map[string]map[string]any{
		"unknown kind":     {"kind": "banana"},
		"missing category": {"category_id": 99999},
		"missing platform": {"platform_id": 99999},
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			rec := doJSON(t, router, http.MethodPatch, "/api/transactions/5", body)
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}

	t.Run("valid kind is accepted", func(t *testing.T) {
		rec := doJSON(t, router, http.MethodPatch, "/api/transactions/5", map[string]any{"kind": "income"})
		assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	})
}

func TestPatchTransaction_SaveRuleDoesNotDuplicate(t *testing.T) {
	st, router, _ := setupDeleteTestRig(t)
	ctx := context.Background()

	before, err := st.Queries().ListCategoryRules(ctx)
	require.NoError(t, err)

	body := map[string]any{"category_id": 1, "save_rule": true}
	for i := 0; i < 2; i++ {
		rec := doJSON(t, router, http.MethodPatch, "/api/transactions/5", body)
		require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	}

	after, err := st.Queries().ListCategoryRules(ctx)
	require.NoError(t, err)
	assert.Len(t, after, len(before)+1)
}

func TestRules_RejectInvalidInput(t *testing.T) {
	_, router, _ := setupDeleteTestRig(t)

	createCases := map[string]map[string]any{
		"missing category":      {"pattern": "X", "category_id": 99999},
		"missing platform":      {"pattern": "X", "category_id": 1, "platform_id": 99999},
		"missing merchant":      {"pattern": "X", "category_id": 1, "merchant_id": 99999},
		"unknown match_field":   {"pattern": "X", "category_id": 1, "match_field": "nonsense"},
		"unknown kind_override": {"pattern": "X", "category_id": 1, "kind_override": "banana"},
	}
	for name, body := range createCases {
		t.Run("create "+name, func(t *testing.T) {
			rec := doJSON(t, router, http.MethodPost, "/api/rules", body)
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}

	updateCases := map[string]map[string]any{
		"blank pattern":         {"pattern": "   "},
		"missing category":      {"category_id": 99999},
		"unknown kind_override": {"kind_override": "banana"},
	}
	for name, body := range updateCases {
		t.Run("update "+name, func(t *testing.T) {
			rec := doJSON(t, router, http.MethodPut, "/api/rules/1", body)
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
}

func TestGetTransactions_RejectsOutOfRangeLimit(t *testing.T) {
	_, router, _ := setupDeleteTestRig(t)
	for _, q := range []string{"limit=0", "limit=-5", "limit=1001"} {
		rec := doJSON(t, router, http.MethodGet, "/api/transactions?"+q, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
	rec := doJSON(t, router, http.MethodGet, "/api/transactions?limit=1000", nil)
	assert.Equal(t, http.StatusOK, rec.Code)
}
