package enrich

import (
	"context"
	"fmt"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Top-ups, currency exchange and bluDeposit placements move your own money and must not
// count as spending;
// Tokopedia QRIS payments land in Shopping instead of Uncategorized.
func TestPipeline_TopUpValasAndTokopediaRules(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "topup-rules-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}

	tests := []struct {
		desc     string
		amount   int64
		wantKind string
		wantCat  string
	}{
		{"Top Up E-Wallet | OVO 081200000001 | 17800000000000000001", -30000000, "untracked_transfer", ""},
		{"Top Up Uang Elektronik | Flazz BCA - 0145000000000001 | 1789000000000001", -2100000, "untracked_transfer", ""},
		{"Beli Valas - Dolar AS | bluAccount | X1790000000000001", -40000000, "untracked_transfer", ""},
		{"Jual Valas - Dolar AS | bluAccount | X1790000000000002", 41000000, "untracked_transfer", ""},
		{"Pembayaran QRIS | PT Tokopedia 59400 | 0460000000a0aaa00001", -10000000, "spend", "Shopping"},
		{"Pembayaran QRIS | Arrabox G500000001 | XxAbCdEfGhIjk5a00001", -2200000, "spend", "Uncategorized"},
		{"Tarik Tunai | A1B2 | 1780000000000003", -10000000, "spend", "Cash"},
		{"Penempatan bluDeposit 1 bulan | bluDeposit bluDeposit 1", -100000000, "internal_transfer", "Savings"},
		{"Pencairan bluDeposit | bluDeposit bluDeposit 1", 100000000, "internal_transfer", "Savings"},
		// Own-money movements and refunds are neither spending nor income.
		{"Tambah Uang Kantong ID# 260101-ABCD-EFGH01", -50000000, "internal_transfer", ""},
		{"Tarik Uang Kantong ID# 260101-ABCD-EFGH02", 20000000, "internal_transfer", ""},
		{"Setoran Tunai | ATM BCA | 1780000000000004", 100000000, "untracked_transfer", ""},
		{"Pencairan Dana dari GoPay ID# 260101-ABCD-EFGH03", 15000000, "untracked_transfer", ""},
		{"PSD02-R ID# 600000000002 example •••• 0000", 5000000, "refund", ""},
	}

	for i, tt := range tests {
		_, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      1,
			ImportID:       imp.ID,
			PostedAt:       fmt.Sprintf("2026-09-%02dT10:00:00+07:00", i+1),
			AmountMinor:    tt.amount,
			RawDescription: tt.desc,
			RowHash:        fmt.Sprintf("topup-rules-%d", i),
		})
		if err != nil {
			t.Fatalf("inserting %q: %v", tt.desc, err)
		}
	}

	// InsertTransaction reports rows affected, not the new ID, so look rows up by description.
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
		if e.Kind != tt.wantKind {
			t.Errorf("%q: kind = %q, want %q", tt.desc, e.Kind, tt.wantKind)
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
