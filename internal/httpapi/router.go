package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/httpapi/web"
)

// ServerConfig contains parameters needed to build the HTTP server router.
type ServerConfig struct {
	Logger *slog.Logger
	Server gen.ServerInterface
}

// HealthResponse represents the health check response body.
type HealthResponse struct {
	Status string `json:"status"`
}

// NewRouter constructs a chi.Mux router with standard middleware and base routes.
func NewRouter(cfg ServerConfig) *chi.Mux {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.RealIP)
	r.Use(middleware.Recoverer)
	if cfg.Logger != nil {
		r.Use(slogMiddleware(cfg.Logger))
	}

	// Base health endpoint
	r.Get("/healthz", HandleHealthz)

	// Mount OpenAPI generated routes directly on base router
	if cfg.Server != nil {
		gen.HandlerWithOptions(cfg.Server, gen.ChiServerOptions{
			BaseRouter: r,
			ErrorHandlerFunc: func(w http.ResponseWriter, r *http.Request, err error) {
				writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			},
		})
	}

	// Mount embedded frontend SPA handler
	spaHandler := web.Handler()
	r.Get("/", spaHandler.ServeHTTP)
	r.Get("/assets/*", spaHandler.ServeHTTP)
	r.NotFound(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api") {
			writeError(w, http.StatusNotFound, "not_found", "endpoint not found")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		spaHandler.ServeHTTP(w, r)
	})

	return r
}

// HandleHealthz responds with health status ok.
func HandleHealthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(HealthResponse{Status: "ok"})
}

func slogMiddleware(logger *slog.Logger) func(next http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)

			latency := time.Since(start)
			logger.Info("http request",
				slog.String("method", r.Method),
				slog.String("path", r.URL.Path),
				slog.Int("status", ww.Status()),
				slog.Int("bytes", ww.BytesWritten()),
				slog.Duration("latency", latency),
				slog.String("request_id", middleware.GetReqID(r.Context())),
			)
		})
	}
}
