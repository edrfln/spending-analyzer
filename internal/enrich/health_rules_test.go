package enrich

import (
	"context"
	"fmt"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Medical payments land in Health by keyword; unrelated payments are left alone.
func TestPipeline_HealthRules(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "health-rules-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}

	tests := []struct {
		desc    string
		wantCat string
	}{
		{"Pembayaran QRIS | ZDental Praktek Dokter Gigi 11500 | 0100000000a0aaa00001", "Health"},
		{"Pembayaran QRIS | Apotek Contoh Sehat 45000 | 0100000000a0aaa00002", "Health"},
		{"Pembayaran QRIS | KLINIK PRATAMA CONTOH 150000 | 0100000000a0aaa00003", "Health"},
		{"Pembayaran QRIS | RS Contoh Rumah Sakit Umum 900000 | 0100000000a0aaa00004", "Health"},
		{"Pembayaran QRIS | Kimia Farma 0123 35000 | 0100000000a0aaa00005", "Health"},
		{"Pembayaran QRIS | Warung Contoh 20000 | 0100000000a0aaa00006", "Uncategorized"},
		{"Pembayaran dengan Jago ID# 0320260729AAAA (0P0a4y - GoBills - GoPay #1 1726868228- 228750-GOBILLS)", "Bills & utilities"},
		{"GoTagihan (GoPay Later)", "PayLater"},
		{"GoTagihan", "Bills & utilities"},
		// A more specific, higher-priority rule still wins over the keywords.
		{"Pembayaran QRIS | PT Tokopedia 59400 | 0100000000a0aaa00007", "Shopping"},
	}

	for i, tt := range tests {
		_, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      1,
			ImportID:       imp.ID,
			PostedAt:       fmt.Sprintf("2026-09-%02dT10:00:00+07:00", i+1),
			AmountMinor:    -1000000,
			RawDescription: tt.desc,
			RowHash:        fmt.Sprintf("health-rules-%d", i),
		})
		if err != nil {
			t.Fatalf("inserting %q: %v", tt.desc, err)
		}
	}

	txns, err := q.ListAllTransactions(ctx)
	if err != nil {
		t.Fatalf("listing transactions: %v", err)
	}
	idByDesc := map[string]int64{}
	for _, tx := range txns {
		idByDesc[tx.RawDescription] = tx.ID
	}

	pipeline := NewPipeline(st, categorize.NewCategorizer(st), []string{"JOHN DOE"})
	if err := pipeline.RecomputeAll(ctx); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}

	catNames := map[int64]string{}
	cats, err := q.ListCategories(ctx)
	if err != nil {
		t.Fatalf("listing categories: %v", err)
	}
	for _, c := range cats {
		catNames[c.ID] = c.Name
	}

	for _, tt := range tests {
		e, err := q.GetEnrichmentByTransactionID(ctx, idByDesc[tt.desc])
		if err != nil {
			t.Fatalf("enrichment for %q: %v", tt.desc, err)
		}
		gotCat := ""
		if e.CategoryID.Valid {
			gotCat = catNames[e.CategoryID.Int64]
		}
		if gotCat != tt.wantCat {
			t.Errorf("%q: category = %q, want %q", tt.desc, gotCat, tt.wantCat)
		}
	}
}
