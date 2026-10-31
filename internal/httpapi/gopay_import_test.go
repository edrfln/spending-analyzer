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

// A GoPay history lists every payment made through GoPay, including ones a bank account paid.
// Only purchases GoPay itself paid are imported; the rest are counted as excluded so they are
// not counted twice with that bank's own statement.
func TestPostApiImports_GoPayHistory(t *testing.T) {
	rig := setupTestRig(t)
	data, err := os.ReadFile(filepath.Join(rig.rootDir, "parsers", "tests", "golden", "gopay_sample.pdf"))
	require.NoError(t, err)

	upload := func() *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rig.router.ServeHTTP(rec, createMultipartRequest(t, "/api/imports", "file", "GoPay Transaction History.pdf", data, nil))
		return rec
	}

	rec := upload()
	require.Equal(t, http.StatusCreated, rec.Code, rec.Body.String())
	var res gen.ImportResult
	require.NoError(t, json.NewDecoder(rec.Body).Decode(&res))
	assert.Equal(t, "gopay", res.Provider)
	assert.Equal(t, 2, res.TotalRows)
	require.NotNil(t, res.ExcludedRows)
	assert.Equal(t, 4, *res.ExcludedRows)
	assert.Equal(t, int64(0), res.OpeningBalance)
	assert.Equal(t, int64(-8350000), res.ClosingBalance)

	// The wallet number printed on the statement is learned like a bank account number.
	assert.Equal(t, "081200000001", listAccounts(t, rig)["gopay"].AccountNo)

	// The same file again is recognised, not stored twice.
	rec = upload()
	assert.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}
