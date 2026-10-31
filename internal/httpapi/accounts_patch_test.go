package httpapi_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
)

func listAccounts(t *testing.T, rig *testRig) map[string]gen.Account {
	t.Helper()
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/accounts", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var accounts []gen.Account
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&accounts))
	byProvider := map[string]gen.Account{}
	for _, a := range accounts {
		byProvider[string(a.Provider)] = a
	}
	return byProvider
}

func patchAccount(t *testing.T, rig *testRig, id int64, accountNo string) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(gen.UpdateAccountRequest{AccountNo: accountNo})
	req := httptest.NewRequest(http.MethodPatch, "/api/accounts/"+jsonID(id), bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rig.router.ServeHTTP(rec, req)
	return rec
}

func jsonID(id int64) string {
	b, _ := json.Marshal(id)
	return string(b)
}

// Importing a statement records its account number.
func TestAccounts_ImportRecordsAccountNumber(t *testing.T) {
	rig := setupTestRig(t)
	require.Empty(t, listAccounts(t, rig)["blu"].AccountNo)

	importBluFixture(t, rig)

	assert.Equal(t, "001122334455", listAccounts(t, rig)["blu"].AccountNo)
}

// A number the user set is normalised, survives later imports, and can be cleared.
func TestAccounts_PatchAccountNumber(t *testing.T) {
	rig := setupTestRig(t)
	blu := listAccounts(t, rig)["blu"]

	rec := patchAccount(t, rig, blu.Id, "0012 3456-7890")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	var updated gen.Account
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&updated))
	assert.Equal(t, "001234567890", updated.AccountNo)

	importBluFixture(t, rig)
	assert.Equal(t, "001234567890", listAccounts(t, rig)["blu"].AccountNo, "an import must not overwrite a number the user set")

	rec = patchAccount(t, rig, blu.Id, "")
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Empty(t, listAccounts(t, rig)["blu"].AccountNo)
}

func TestAccounts_PatchAccountNumber_Errors(t *testing.T) {
	rig := setupTestRig(t)
	blu := listAccounts(t, rig)["blu"]

	assert.Equal(t, http.StatusBadRequest, patchAccount(t, rig, blu.Id, "12-34").Code, "too few digits")
	assert.Equal(t, http.StatusBadRequest, patchAccount(t, rig, blu.Id, "123456789012345678901").Code, "too many digits")
	assert.Equal(t, http.StatusNotFound, patchAccount(t, rig, 9999, "001234567890").Code)
}
