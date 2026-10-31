package httpapi_test

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

type kindRig struct {
	st     *store.Store
	router http.Handler
	ids    map[string]int64 // transaction id by raw description
}

// setupKindRig stores the given outgoing transactions (all on account 1) and categorizes them.
func setupKindRig(t *testing.T, descs []string) *kindRig {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "kind.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })
	q := st.Queries()

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "kind-override-test"})
	require.NoError(t, err)
	for i, d := range descs {
		_, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      1,
			ImportID:       imp.ID,
			PostedAt:       fmt.Sprintf("2026-09-%02dT10:00:00+07:00", i+1),
			AmountMinor:    -2000000,
			RawDescription: d,
			RowHash:        fmt.Sprintf("kind-override-%d", i),
		})
		require.NoError(t, err)
	}

	pipeline := enrich.NewPipeline(st, categorize.NewCategorizer(st), []string{"JOHN DOE"})
	require.NoError(t, pipeline.RecomputeAll(ctx))

	ingestSvc := ingest.NewService(st)
	server := httpapi.NewServer(st, ingestSvc, nil, httpapi.WithEnrichPipeline(pipeline))
	router := httpapi.NewRouter(httpapi.ServerConfig{Server: server})

	txns, err := q.ListAllTransactions(ctx)
	require.NoError(t, err)
	ids := map[string]int64{}
	for _, tx := range txns {
		ids[tx.RawDescription] = tx.ID
	}
	return &kindRig{st: st, router: router, ids: ids}
}

func (r *kindRig) kindAndCategory(t *testing.T, desc string) (string, string) {
	t.Helper()
	ctx := context.Background()
	e, err := r.st.Queries().GetEnrichmentByTransactionID(ctx, r.ids[desc])
	require.NoError(t, err)
	cat := ""
	if e.CategoryID.Valid {
		c, err := r.st.Queries().GetCategoryByID(ctx, e.CategoryID.Int64)
		require.NoError(t, err)
		cat = c.Name
	}
	return e.Kind, cat
}

func (r *kindRig) categoryID(t *testing.T, name string) int64 {
	t.Helper()
	cats, err := r.st.Queries().ListCategories(context.Background())
	require.NoError(t, err)
	for _, c := range cats {
		if c.Name == name {
			return c.ID
		}
	}
	t.Fatalf("category %q not found", name)
	return 0
}

// OVO has no e-statement, so a top-up to it is the last the app sees of that money. The user
// can count such a top-up as spending, once or for every matching transaction, even though
// built-in rules set top-ups aside.
func TestPatchTransaction_CountSetAsideTopUpAsSpending(t *testing.T) {
	const (
		ovo1 = "Top Up E-Wallet | OVO 081200000001 | 17800000000000000001"
		ovo2 = "Top Up E-Wallet | OVO 081200000001 | 17800000000000000002"
		dana = "Top Up E-Wallet | DANA 081200000002 | 17800000000000000003"
	)
	rig := setupKindRig(t, []string{ovo1, ovo2, dana})
	for _, d := range []string{ovo1, ovo2, dana} {
		kind, _ := rig.kindAndCategory(t, d)
		require.Equal(t, "untracked_transfer", kind, "built-in rule sets top-ups aside: %s", d)
	}

	shopping := rig.categoryID(t, "Shopping")
	rec := doJSON(t, rig.router, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", rig.ids[ovo1]),
		map[string]any{"kind": "spend", "category_id": shopping, "save_rule": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	kind, cat := rig.kindAndCategory(t, ovo1)
	assert.Equal(t, "spend", kind)
	assert.Equal(t, "Shopping", cat)

	// The saved rule reaches the other OVO top-up, but not DANA's.
	kind, cat = rig.kindAndCategory(t, ovo2)
	assert.Equal(t, "spend", kind)
	assert.Equal(t, "Shopping", cat)
	kind, _ = rig.kindAndCategory(t, dana)
	assert.Equal(t, "untracked_transfer", kind)

	rules, err := rig.st.Queries().ListCategoryRules(context.Background())
	require.NoError(t, err)
	var saved *sqlc.CategoryRule
	for i, r := range rules {
		if r.Pattern == "OVO" {
			saved = &rules[i]
		}
	}
	require.NotNil(t, saved, "expected a rule for OVO")
	assert.Equal(t, "spend", saved.KindOverride.String)
	assert.Greater(t, saved.Priority, int64(160), "must outrank the built-in top-up rule")
}

// The same works the other way: set a payment aside without a category, for one transaction
// or for everything that matches.
func TestPatchTransaction_SetSpendAside(t *testing.T) {
	const (
		a = "Pembayaran QRIS | Warung Contoh 20000 | 0100000000a0aaa00001"
		b = "Pembayaran QRIS | Warung Contoh 35000 | 0100000000a0aaa00002"
	)
	rig := setupKindRig(t, []string{a, b})

	// Only this transaction.
	rec := doJSON(t, rig.router, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", rig.ids[a]),
		map[string]any{"kind": "untracked_transfer"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	kind, _ := rig.kindAndCategory(t, a)
	assert.Equal(t, "untracked_transfer", kind)
	kind, _ = rig.kindAndCategory(t, b)
	assert.Equal(t, "spend", kind, "without a rule the other transaction is untouched")

	// All matching transactions, with no category involved.
	rec = doJSON(t, rig.router, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", rig.ids[a]),
		map[string]any{"kind": "untracked_transfer", "save_rule": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	kind, _ = rig.kindAndCategory(t, b)
	assert.Equal(t, "untracked_transfer", kind)

	// Saving the same rule again does not duplicate it.
	before, err := rig.st.Queries().ListCategoryRules(context.Background())
	require.NoError(t, err)
	rec = doJSON(t, rig.router, http.MethodPatch, fmt.Sprintf("/api/transactions/%d", rig.ids[a]),
		map[string]any{"kind": "untracked_transfer", "save_rule": true})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	after, err := rig.st.Queries().ListCategoryRules(context.Background())
	require.NoError(t, err)
	assert.Len(t, after, len(before))
}
