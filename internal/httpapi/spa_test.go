package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func TestSPA_EmbeddedServing(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "spa_test.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	defer st.Close()

	ingestSvc := ingest.NewService(st)
	server := httpapi.NewServer(st, ingestSvc, nil)
	router := httpapi.NewRouter(httpapi.ServerConfig{
		Server: server,
	})

	// 1. Root path "/" serves HTML containing spending analyzer
	t.Run("RootPath_ServesIndexHTML", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Header().Get("Content-Type"), "text/html")
		body, _ := io.ReadAll(rec.Body)
		assert.Contains(t, string(body), "<div id=\"root\"></div>")
		assert.Contains(t, string(body), "Spending Analyzer")
	})

	// 2. Client-side route "/breakdown" falls back to index.html
	t.Run("ClientSideRoute_ServesIndexHTMLFallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/breakdown", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Header().Get("Content-Type"), "text/html")
		body, _ := io.ReadAll(rec.Body)
		assert.Contains(t, string(body), "<div id=\"root\"></div>")
	})

	// 3. Client-side route "/transactions" falls back to index.html
	t.Run("ClientSideRoute_Transactions_ServesIndexHTMLFallback", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/transactions", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Header().Get("Content-Type"), "text/html")
		body, _ := io.ReadAll(rec.Body)
		assert.Contains(t, string(body), "<div id=\"root\"></div>")
	})

	// 4. API 404 does NOT serve index.html
	t.Run("APINotFound_ReturnsJSON_NotHTML", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/doesnotexist", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusNotFound, rec.Result().StatusCode)
		assert.True(t, strings.Contains(rec.Header().Get("Content-Type"), "application/json"))
		body, _ := io.ReadAll(rec.Body)
		assert.NotContains(t, string(body), "<html")
		assert.Contains(t, string(body), "not_found")
	})

	// 5. Normal API and healthz endpoints work as expected
	t.Run("Healthz_WorksAlongsideSPA", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	})

	// 6. PWA shell files are served with correct types and are never cached long-term
	t.Run("PWA_ManifestAndServiceWorker", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/manifest.webmanifest", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Equal(t, "application/manifest+json", rec.Header().Get("Content-Type"))
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
		body, _ := io.ReadAll(rec.Body)
		assert.Contains(t, string(body), `"theme_color": "#EDF0EA"`)

		req = httptest.NewRequest(http.MethodGet, "/sw.js", nil)
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		assert.Equal(t, http.StatusOK, rec.Result().StatusCode)
		assert.Contains(t, rec.Header().Get("Content-Type"), "javascript")
		assert.Equal(t, "no-cache", rec.Header().Get("Cache-Control"))
		body, _ = io.ReadAll(rec.Body)
		assert.Contains(t, string(body), "/api")
	})
}
