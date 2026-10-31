package httpapi_test

import (
	"encoding/json"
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

// Bank Saqu statements arrive password-protected: the upload asks for the password,
// rejects a wrong one, and imports with the right one.
func TestPostApiImports_SaquPasswordProtected(t *testing.T) {
	rig := setupTestRig(t)
	data, err := os.ReadFile(filepath.Join(rig.rootDir, "parsers", "tests", "golden", "saqu_sample_locked.pdf"))
	require.NoError(t, err)

	upload := func(password string) *httptest.ResponseRecorder {
		fields := map[string]string{}
		if password != "" {
			fields["password"] = password
		}
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, createMultipartRequest(t, "/api/imports", "file", "BankSaqu_e-Statement.pdf", data, fields))
		return rec
	}

	for _, pw := range []string{"", "wrong"} {
		rec := upload(pw)
		require.Equal(t, http.StatusUnprocessableEntity, rec.Code, rec.Body.String())
		var e gen.ErrorResponse
		require.NoError(t, json.NewDecoder(rec.Body).Decode(&e))
		assert.Equal(t, "password_required", e.Error)
		require.NotNil(t, e.Message)
		assert.False(t, strings.Contains(*e.Message, "fake-secret"), "the password must never be echoed back")
	}

	rec := upload("fake-secret")
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var res gen.ImportResult
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&res))
	assert.Equal(t, "saqu", string(res.Provider))
	assert.Equal(t, 3, res.TotalRows)

	// The statement's account number is learned on import, like Blu's.
	assert.Equal(t, "10000000001", listAccounts(t, rig)["saqu"].AccountNo)
}
