package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func setupRulesTestRig(t *testing.T) (*store.Store, http.Handler) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "rules_crud_test.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	ingestSvc := ingest.NewService(st)
	pipeline := enrich.NewPipeline(st, nil, []string{"JOHN DOE"})
	server := httpapi.NewServer(st, ingestSvc, nil,
		httpapi.WithEnrichPipeline(pipeline),
	)
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Server: server,
	})

	return st, router
}

func TestRules_FullCRUD_Lifecycle(t *testing.T) {
	_, router := setupRulesTestRig(t)

	// 1. CREATE rule
	createPayload := gen.CreateCategoryRuleRequest{
		Pattern:    "CUSTOM_TEST_MERCHANT",
		CategoryId: 1, // Food
		Priority:   ptr(150),
	}
	body, _ := json.Marshal(createPayload)
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/rules", bytes.NewReader(body))
	reqCreate.Header.Set("Content-Type", "application/json")
	recCreate := httptest.NewRecorder()
	router.ServeHTTP(recCreate, reqCreate)

	require.Equal(t, http.StatusCreated, recCreate.Result().StatusCode)
	var createdRule gen.CategoryRule
	require.NoError(t, json.NewDecoder(recCreate.Body).Decode(&createdRule))
	assert.Equal(t, "CUSTOM_TEST_MERCHANT", createdRule.Pattern)
	assert.Equal(t, 150, createdRule.Priority)
	ruleID := createdRule.Id

	// 2. READ rule by ID
	reqGet := httptest.NewRequest(http.MethodGet, "/api/rules/"+itoa(ruleID), nil)
	recGet := httptest.NewRecorder()
	router.ServeHTTP(recGet, reqGet)

	assert.Equal(t, http.StatusOK, recGet.Result().StatusCode)
	var fetchedRule gen.CategoryRule
	require.NoError(t, json.NewDecoder(recGet.Body).Decode(&fetchedRule))
	assert.Equal(t, ruleID, fetchedRule.Id)
	assert.Equal(t, "CUSTOM_TEST_MERCHANT", fetchedRule.Pattern)

	// 3. UPDATE rule
	updatePayload := gen.UpdateCategoryRuleRequest{
		Pattern:    ptr("UPDATED_TEST_MERCHANT"),
		CategoryId: ptr(int64(2)), // Groceries
		Priority:   ptr(200),
	}
	updateBody, _ := json.Marshal(updatePayload)
	reqUpdate := httptest.NewRequest(http.MethodPut, "/api/rules/"+itoa(ruleID), bytes.NewReader(updateBody))
	reqUpdate.Header.Set("Content-Type", "application/json")
	recUpdate := httptest.NewRecorder()
	router.ServeHTTP(recUpdate, reqUpdate)

	assert.Equal(t, http.StatusOK, recUpdate.Result().StatusCode)
	var updatedRule gen.CategoryRule
	require.NoError(t, json.NewDecoder(recUpdate.Body).Decode(&updatedRule))
	assert.Equal(t, ruleID, updatedRule.Id)
	assert.Equal(t, "UPDATED_TEST_MERCHANT", updatedRule.Pattern)
	assert.Equal(t, 200, updatedRule.Priority)
	if assert.NotNil(t, updatedRule.CategoryId) {
		assert.Equal(t, int64(2), *updatedRule.CategoryId)
	}

	// 4. DELETE rule
	reqDelete := httptest.NewRequest(http.MethodDelete, "/api/rules/"+itoa(ruleID), nil)
	recDelete := httptest.NewRecorder()
	router.ServeHTTP(recDelete, reqDelete)

	assert.Equal(t, http.StatusOK, recDelete.Result().StatusCode)
	var deleteResp gen.DeleteCategoryRuleResponse
	require.NoError(t, json.NewDecoder(recDelete.Body).Decode(&deleteResp))
	assert.Equal(t, ruleID, deleteResp.DeletedRuleId)

	// 5. READ deleted rule returns 404
	reqGetDeleted := httptest.NewRequest(http.MethodGet, "/api/rules/"+itoa(ruleID), nil)
	recGetDeleted := httptest.NewRecorder()
	router.ServeHTTP(recGetDeleted, reqGetDeleted)
	assert.Equal(t, http.StatusNotFound, recGetDeleted.Result().StatusCode)

	// 6. UPDATE non-existent rule returns 404
	reqUpdate404 := httptest.NewRequest(http.MethodPut, "/api/rules/99999", bytes.NewReader(updateBody))
	reqUpdate404.Header.Set("Content-Type", "application/json")
	recUpdate404 := httptest.NewRecorder()
	router.ServeHTTP(recUpdate404, reqUpdate404)
	assert.Equal(t, http.StatusNotFound, recUpdate404.Result().StatusCode)

	// 7. DELETE non-existent rule returns 404
	reqDelete404 := httptest.NewRequest(http.MethodDelete, "/api/rules/99999", nil)
	recDelete404 := httptest.NewRecorder()
	router.ServeHTTP(recDelete404, reqDelete404)
	assert.Equal(t, http.StatusNotFound, recDelete404.Result().StatusCode)
}

func itoa(n int64) string {
	return strconvFormat(n)
}

func strconvFormat(n int64) string {
	var buf [20]byte
	i := len(buf) - 1
	neg := false
	if n < 0 {
		neg = true
		n = -n
	}
	if n == 0 {
		return "0"
	}
	for n > 0 {
		buf[i] = byte('0' + n%10)
		n /= 10
		i--
	}
	if neg {
		buf[i] = '-'
		i--
	}
	return string(buf[i+1:])
}

func ptr[T any](v T) *T {
	return &v
}

