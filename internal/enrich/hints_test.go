package enrich

import (
	"context"
	"database/sql"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func TestMatchPaymentHints(t *testing.T) {
	accounts := map[int64]sqlc.Account{
		1: {ID: 1, Provider: "jago"},
		2: {ID: 2, Provider: "gopay"},
	}
	debit := func(id, acc int64, at string, amt int64) sqlc.Transaction {
		return sqlc.Transaction{ID: id, AccountID: acc, PostedAt: at, AmountMinor: amt}
	}
	hint := func(at string, amt int64, merchant, ref string) sqlc.PaymentHint {
		return sqlc.PaymentHint{PostedAt: at, AmountMinor: amt, Merchant: merchant, Ref: ref}
	}

	t.Run("pairs equal amounts by nearest time, one hint per debit", func(t *testing.T) {
		txns := []sqlc.Transaction{
			debit(1, 1, "2026-09-10T08:00:00+07:00", -1150000),
			debit(2, 1, "2026-09-10T18:00:00+07:00", -1150000),
		}
		hints := []sqlc.PaymentHint{
			hint("2026-09-10T18:01:00+07:00", -1150000, "Kopi Contoh", "b"),
			hint("2026-09-10T08:02:00+07:00", -1150000, "Warung Contoh", "a"),
		}
		got := MatchPaymentHints(txns, hints, accounts, nil)
		if got[1] != "Warung Contoh" || got[2] != "Kopi Contoh" {
			t.Fatalf("got %v", got)
		}
	})

	t.Run("overlapping statements count a payment once", func(t *testing.T) {
		txns := []sqlc.Transaction{
			debit(1, 1, "2026-09-10T08:00:00+07:00", -500000),
			debit(2, 1, "2026-09-10T08:05:00+07:00", -500000),
		}
		hints := []sqlc.PaymentHint{
			hint("2026-09-10T08:01:00+07:00", -500000, "Toko Contoh", "same"),
			hint("2026-09-10T08:01:00+07:00", -500000, "Toko Contoh", "same"),
		}
		got := MatchPaymentHints(txns, hints, accounts, nil)
		if len(got) != 1 {
			t.Fatalf("one payment must label one debit, got %v", got)
		}
	})

	t.Run("ignores other amounts, far times, gopay debits, manual and credits", func(t *testing.T) {
		txns := []sqlc.Transaction{
			debit(1, 1, "2026-09-10T08:00:00+07:00", -600000), // other amount
			debit(2, 1, "2026-09-12T08:00:00+07:00", -500000), // two days apart
			debit(3, 2, "2026-09-10T08:00:00+07:00", -500000), // inside GoPay
			debit(4, 1, "2026-09-10T08:00:00+07:00", -500000), // settled by hand
			debit(5, 1, "2026-09-10T08:00:00+07:00", 500000),  // credit
		}
		hints := []sqlc.PaymentHint{hint("2026-09-10T08:01:00+07:00", -500000, "Toko Contoh", "x")}
		got := MatchPaymentHints(txns, hints, accounts, map[int64]bool{4: true})
		if len(got) != 0 {
			t.Fatalf("got %v", got)
		}
	})
}

// A bank debit that only says "GoPay" takes its category from the merchant the GoPay
// statement names for the same payment.
func TestPipeline_PaymentHintCategorisesBankDebit(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "payment-hint-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}
	for i, amt := range []int64{-4500000, -7700000} {
		if _, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID:      1,
			ImportID:       imp.ID,
			PostedAt:       "2026-09-10T10:00:00+07:00",
			AmountMinor:    amt,
			RawDescription: "Pembayaran GoPay | 0100000000a0aaa0000" + string(rune('1'+i)),
			RowHash:        "payment-hint-" + string(rune('1'+i)),
		}); err != nil {
			t.Fatalf("inserting transaction: %v", err)
		}
	}
	// A broad rule on the bank's own wording must not beat the merchant the hint names.
	food, err := q.GetCategoryByName(ctx, "Food")
	if err != nil {
		t.Fatalf("food category: %v", err)
	}
	if _, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority: 200, MatchField: "raw_description", Pattern: "GoPay",
		CategoryID: sql.NullInt64{Int64: food.ID, Valid: true},
	}); err != nil {
		t.Fatalf("creating rule: %v", err)
	}
	if err := q.InsertPaymentHint(ctx, sqlc.InsertPaymentHintParams{
		ImportID: imp.ID, PostedAt: "2026-09-10T10:01:00+07:00", AmountMinor: -4500000, Merchant: "Apotek Contoh Sehat", Ref: "r1",
	}); err != nil {
		t.Fatalf("inserting hint: %v", err)
	}

	if err := NewPipeline(st, categorize.NewCategorizer(st), nil).RecomputeAll(ctx); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}

	cats := map[int64]string{}
	list, _ := q.ListCategories(ctx)
	for _, c := range list {
		cats[c.ID] = c.Name
	}
	txns, _ := q.ListAllTransactions(ctx)
	for _, tx := range txns {
		e, err := q.GetEnrichmentByTransactionID(ctx, tx.ID)
		if err != nil {
			t.Fatalf("enrichment: %v", err)
		}
		want := "Food" // the broad GoPay rule still applies without a hint
		if tx.AmountMinor == -4500000 {
			want = "Health"
		}
		if got := cats[e.CategoryID.Int64]; got != want {
			t.Errorf("amount %d: category = %q, want %q", tx.AmountMinor, got, want)
		}
	}
}

// The matched merchant is stored so the transaction list can show it.
func TestPipeline_SavesTransactionHint(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "txn-hint-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}
	if _, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID: 1, ImportID: imp.ID, PostedAt: "2026-09-10T10:00:00+07:00", AmountMinor: -4500000,
		RawDescription: "Pembayaran dengan Jago ID# 1 (GoPay)", RowHash: "txn-hint-1",
	}); err != nil {
		t.Fatalf("inserting transaction: %v", err)
	}
	if err := q.InsertPaymentHint(ctx, sqlc.InsertPaymentHintParams{
		ImportID: imp.ID, PostedAt: "2026-09-10T10:01:00+07:00", AmountMinor: -4500000, Merchant: "GoTagihan", Ref: "r1",
	}); err != nil {
		t.Fatalf("inserting hint: %v", err)
	}
	p := NewPipeline(st, categorize.NewCategorizer(st), nil)
	for i := 0; i < 2; i++ { // recompute twice: the saved hint must not duplicate or go stale
		if err := p.RecomputeAll(ctx); err != nil {
			t.Fatalf("RecomputeAll: %v", err)
		}
	}
	rows, err := q.ListTransactionsWithEnrichment(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %d, err = %v", len(rows), err)
	}
	if rows[0].PaymentHint != "GoTagihan" {
		t.Fatalf("payment hint = %q", rows[0].PaymentHint)
	}
}

// Paying the GoPay Later bill from a bank settles purchases already counted from the GoPay
// statement, so it is set aside; the purchases themselves are not.
func TestPipeline_GoPayLaterRepaymentIsSetAside(t *testing.T) {
	ctx := context.Background()
	st := setupTestStore(t)
	q := st.Queries()
	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{AccountID: 1, FileHash: "later-repay-test"})
	if err != nil {
		t.Fatalf("creating import: %v", err)
	}
	descs := []string{
		"Pembayaran dengan Jago ID# 1 (0P0a4y - GoPay Later)",
		"Pembayaran dengan Jago ID# 2 (GPoaByills - GoPay Later #1- GOBILLS)",
		"Apotek Contoh [Later]",
		"GoTagihan", // the same repayment as the GoPay statement lists it
		"Pembayaran dengan Jago ID# 3 (0P0a4y - GoBills - GoPay #1 1726868228- 228750-GOBILLS)",
		"Pembayaran dengan Jago ID# 4 (0P0a4y - Gopay - Generic GOBILLS payment)", // coffee: Jago prints GOBILLS everywhere
	}
	for i, d := range descs {
		if _, err := q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
			AccountID: 1, ImportID: imp.ID, PostedAt: "2026-09-10T10:00:00+07:00", AmountMinor: -5000000,
			RawDescription: d, RowHash: "later-repay-" + string(rune('a'+i)),
		}); err != nil {
			t.Fatalf("inserting: %v", err)
		}
	}
	if err := NewPipeline(st, categorize.NewCategorizer(st), nil).RecomputeAll(ctx); err != nil {
		t.Fatalf("RecomputeAll: %v", err)
	}
	txns, _ := q.ListAllTransactions(ctx)
	for _, tx := range txns {
		e, err := q.GetEnrichmentByTransactionID(ctx, tx.ID)
		if err != nil {
			t.Fatalf("enrichment: %v", err)
		}
		want := "untracked_transfer"
		if tx.RawDescription == descs[2] || tx.RawDescription == descs[5] {
			want = "spend"
		}
		if e.Kind != want {
			t.Errorf("%q: kind = %q, want %q", tx.RawDescription, e.Kind, want)
		}
	}
}
