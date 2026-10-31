package store_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func TestQueries_SeededAccounts(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	require.NotNil(t, q)

	accounts, err := q.ListAccounts(ctx)
	require.NoError(t, err)
	assert.Len(t, accounts, 6)

	expectedProviders := map[string]struct {
		name    string
		kind    string
		isOwn   int64
		tracked int64
	}{
		"blu":     {name: "Blu (BCA Digital)", kind: "bank", isOwn: 1, tracked: 1},
		"jago":    {name: "Jago · Kantong Utama", kind: "bank", isOwn: 1, tracked: 1},
		"seabank": {name: "SeaBank", kind: "bank", isOwn: 1, tracked: 1},
		"gopay":   {name: "GoPay", kind: "ewallet", isOwn: 1, tracked: 1},
		"saqu":    {name: "Saqu", kind: "bank", isOwn: 1, tracked: 1},
		"bca":     {name: "BCA", kind: "bank", isOwn: 1, tracked: 0},
	}

	for _, acc := range accounts {
		exp, ok := expectedProviders[acc.Provider]
		require.True(t, ok, "unexpected provider: %s", acc.Provider)
		assert.Equal(t, exp.name, acc.Name)
		assert.Equal(t, exp.kind, acc.Kind)
		assert.Equal(t, exp.isOwn, acc.IsOwn)
		assert.Equal(t, exp.tracked, acc.Tracked)

		// Test GetAccountByID
		byID, err := q.GetAccountByID(ctx, acc.ID)
		require.NoError(t, err)
		assert.Equal(t, acc, byID)
	}

	// Test GetAccountByProvider
	bluAcc, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)
	assert.Equal(t, "blu", bluAcc.Provider)
	assert.Equal(t, "Blu (BCA Digital)", bluAcc.Name)
	assert.Equal(t, int64(1), bluAcc.Tracked)
}

func TestQueries_SeededCategories(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()
	categories, err := q.ListCategories(ctx)
	require.NoError(t, err)
	assert.Len(t, categories, 13)

	expectedCategories := map[string]struct {
		color    string
		excluded int64
	}{
		"Food":                {color: "#C8344B", excluded: 0},
		"Groceries":           {color: "#2E6DB4", excluded: 0},
		"Shopping":            {color: "#3E8E5A", excluded: 0},
		"Transport & travel":  {color: "#7A4FA0", excluded: 0},
		"Bills & utilities":   {color: "#8C6A3A", excluded: 0},
		"Entertainment":       {color: "#6E7B85", excluded: 0},
		"Pets":                {color: "#2F8C8C", excluded: 0},
		"Transfers to people": {color: "#B4772A", excluded: 0},
		"PayLater":            {color: "#9A3E7A", excluded: 0},
		"Cash":                {color: "#6B7F1F", excluded: 0},
		"Health":              {color: "#D45D8A", excluded: 0},
		"Savings":             {color: "#55615F", excluded: 1},
		"Uncategorized":       {color: "#6E7B85", excluded: 0},
	}

	for _, cat := range categories {
		exp, ok := expectedCategories[cat.Name]
		require.True(t, ok, "unexpected category: %s", cat.Name)
		assert.Equal(t, exp.color, cat.Color)
		assert.Equal(t, exp.excluded, cat.ExcludedFromSpending)

		byName, err := q.GetCategoryByName(ctx, cat.Name)
		require.NoError(t, err)
		assert.Equal(t, cat.ID, byName.ID)
	}
}

func TestQueries_SeededPlatformsAndMerchants(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// 1. Platforms
	platforms, err := q.ListPlatforms(ctx)
	require.NoError(t, err)
	assert.Len(t, platforms, 6)

	expectedPlatforms := []string{"Astro", "GoFood", "GoRide", "Indomaret", "Shopee", "TIX ID"}
	platformNames := make([]string, len(platforms))
	for i, p := range platforms {
		platformNames[i] = p.Name
		byID, err := q.GetPlatformByID(ctx, p.ID)
		require.NoError(t, err)
		assert.Equal(t, p.Name, byID.Name)
	}
	assert.Equal(t, expectedPlatforms, platformNames)

	// 2. Merchants
	merchants, err := q.ListMerchants(ctx)
	require.NoError(t, err)
	assert.Len(t, merchants, 17)

	goRide, err := q.GetMerchantByName(ctx, "GoRide")
	require.NoError(t, err)
	assert.Equal(t, "GoRide", goRide.Name)
	require.True(t, goRide.DefaultCategoryID.Valid)
	require.True(t, goRide.DefaultPlatformID.Valid)

	// Verify GoRide linked category is "Transport & travel"
	cat, err := q.GetCategoryByID(ctx, goRide.DefaultCategoryID.Int64)
	require.NoError(t, err)
	assert.Equal(t, "Transport & travel", cat.Name)
}

func TestQueries_SeededCategoryRules(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	rules, err := q.ListCategoryRules(ctx)
	require.NoError(t, err)
	assert.Len(t, rules, 33)

	// Verify priority ordering: highest first
	assert.Equal(t, int64(160), rules[0].Priority)
	assert.Equal(t, "Top Up E-Wallet", rules[0].Pattern)

	assert.Equal(t, int64(10), rules[len(rules)-1].Priority)
	assert.Equal(t, "HUMBLE BAKER", rules[len(rules)-1].Pattern)

	// Check rule by ID
	firstRule, err := q.GetCategoryRuleByID(ctx, rules[0].ID)
	require.NoError(t, err)
	assert.Equal(t, "Top Up E-Wallet", firstRule.Pattern)
	assert.Equal(t, "raw_description", firstRule.MatchField)
}

func TestQueries_InsertTransaction_And_Deduplication(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// 1. Get an existing account (Blu)
	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	// 2. Create an import record
	now := time.Now().UTC().Format(time.RFC3339)
	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:      blu.ID,
		FileHash:       "sha256_mock_statement_hash_1",
		PeriodStart:    sql.NullString{String: "2026-01-01", Valid: true},
		PeriodEnd:      sql.NullString{String: "2026-01-31", Valid: true},
		OpeningBalance: 10000000,
		ClosingBalance: 5000000,
	})
	require.NoError(t, err)
	assert.Positive(t, imp.ID)

	// 3. Define transaction parameters
	txParams := sqlc.InsertTransactionParams{
		AccountID:           blu.ID,
		ImportID:            imp.ID,
		PostedAt:            now,
		AmountMinor:         -1500000, // Rp 15.000,00
		BalanceMinor:        8500000,
		RawDescription:      "QRIS GO-FOOD",
		TxnType:             "DB",
		CounterpartyName:    "GoFood Merchant",
		CounterpartyBank:    "BCA",
		CounterpartyAccount: "1234567890",
		Ref:                 "REF123456",
		RowHash:             "mock_row_hash_abc_123",
	}

	// First insert: rowsAffected must be 1, err must be nil
	rowsAffected1, err := q.InsertTransaction(ctx, txParams)
	require.NoError(t, err)
	assert.Equal(t, int64(1), rowsAffected1, "first transaction insertion should affect 1 row")

	// Query inserted transaction by row_hash
	tx, err := q.GetTransactionByRowHash(ctx, txParams.RowHash)
	require.NoError(t, err)
	assert.Equal(t, blu.ID, tx.AccountID)
	assert.Equal(t, imp.ID, tx.ImportID)
	assert.Equal(t, int64(-1500000), tx.AmountMinor)
	assert.Equal(t, "QRIS GO-FOOD", tx.RawDescription)
	assert.Equal(t, txParams.RowHash, tx.RowHash)

	// Query inserted transaction by ID
	txByID, err := q.GetTransactionByID(ctx, tx.ID)
	require.NoError(t, err)
	assert.Equal(t, tx.ID, txByID.ID)
	assert.Equal(t, tx.RowHash, txByID.RowHash)

	// Second insert with SAME row_hash: ON CONFLICT (row_hash) DO NOTHING
	// rowsAffected must be 0, err must be nil
	rowsAffected2, err := q.InsertTransaction(ctx, txParams)
	require.NoError(t, err)
	assert.Equal(t, int64(0), rowsAffected2, "duplicate transaction insertion must affect 0 rows (deduplication)")

	// Third insert with identical row_hash again
	rowsAffected3, err := q.InsertTransaction(ctx, txParams)
	require.NoError(t, err)
	assert.Equal(t, int64(0), rowsAffected3, "subsequent duplicate transaction insertion must affect 0 rows")

	// Verify only 1 transaction exists for account
	accTxs, err := q.ListTransactionsByAccount(ctx, blu.ID)
	require.NoError(t, err)
	assert.Len(t, accTxs, 1)

	// Verify only 1 transaction exists for import
	impTxs, err := q.ListTransactionsByImport(ctx, imp.ID)
	require.NoError(t, err)
	assert.Len(t, impTxs, 1)
}

func TestQueries_Enrichment_Lifecycle(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	blu, err := q.GetAccountByProvider(ctx, "blu")
	require.NoError(t, err)

	imp, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID: blu.ID,
		FileHash:  "hash_enrichment_test",
	})
	require.NoError(t, err)

	_, err = q.InsertTransaction(ctx, sqlc.InsertTransactionParams{
		AccountID:      blu.ID,
		ImportID:       imp.ID,
		PostedAt:       "2026-01-20T12:00:00Z",
		AmountMinor:    -2500000,
		BalanceMinor:   7500000,
		RawDescription: "GO-FOOD Order",
		TxnType:        "DB",
		RowHash:        "row_hash_enrichment_test",
	})
	require.NoError(t, err)

	tx, err := q.GetTransactionByRowHash(ctx, "row_hash_enrichment_test")
	require.NoError(t, err)

	foodCat, err := q.GetCategoryByName(ctx, "Food")
	require.NoError(t, err)

	goFoodPlat, err := q.GetPlatformByName(ctx, "GoFood")
	require.NoError(t, err)

	// 1. Initial Upsert
	enr1, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
		CategoryID:    sql.NullInt64{Int64: foodCat.ID, Valid: true},
		PlatformID:    sql.NullInt64{Int64: goFoodPlat.ID, Valid: true},
		IsOneOff:      0,
		IsManual:      0,
	})
	require.NoError(t, err)
	assert.Equal(t, tx.ID, enr1.TransactionID)
	assert.Equal(t, "spend", enr1.Kind)
	assert.Equal(t, foodCat.ID, enr1.CategoryID.Int64)

	// 2. Fetch by transaction ID
	enrFetched, err := q.GetEnrichmentByTransactionID(ctx, tx.ID)
	require.NoError(t, err)
	assert.Equal(t, enr1.TransactionID, enrFetched.TransactionID)
	assert.Equal(t, enr1.Kind, enrFetched.Kind)

	// 3. Upsert update (manual override)
	groceriesCat, err := q.GetCategoryByName(ctx, "Groceries")
	require.NoError(t, err)

	enr2, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
		TransactionID: tx.ID,
		Kind:          "spend",
		CategoryID:    sql.NullInt64{Int64: groceriesCat.ID, Valid: true},
		PlatformID:    sql.NullInt64{Int64: goFoodPlat.ID, Valid: true},
		IsOneOff:      1,
		IsManual:      1,
	})
	require.NoError(t, err)
	assert.Equal(t, groceriesCat.ID, enr2.CategoryID.Int64)
	assert.Equal(t, int64(1), enr2.IsManual)
	assert.Equal(t, int64(1), enr2.IsOneOff)

	// 4. Delete enrichment
	err = q.DeleteEnrichment(ctx, tx.ID)
	require.NoError(t, err)

	_, err = q.GetEnrichmentByTransactionID(ctx, tx.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestQueries_EntityCRUD(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer func() {
		require.NoError(t, s.Close())
	}()

	q := s.Queries()

	// 1. Account CRUD
	newAcc, err := q.CreateAccount(ctx, sqlc.CreateAccountParams{
		Provider:  "mandiri",
		AccountNo: "123000999",
		Name:      "Bank Mandiri",
		Kind:      "bank",
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)
	assert.Equal(t, "mandiri", newAcc.Provider)

	updatedAcc, err := q.UpdateAccount(ctx, sqlc.UpdateAccountParams{
		ID:        newAcc.ID,
		Provider:  "mandiri",
		AccountNo: "123000999_updated",
		Name:      "Bank Mandiri Utama",
		Kind:      "bank",
		IsOwn:     1,
		Tracked:   1,
	})
	require.NoError(t, err)
	assert.Equal(t, "123000999_updated", updatedAcc.AccountNo)

	err = q.DeleteAccount(ctx, newAcc.ID)
	require.NoError(t, err)
	_, err = q.GetAccountByID(ctx, newAcc.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// 2. Category CRUD
	newCat, err := q.CreateCategory(ctx, sqlc.CreateCategoryParams{
		Name:                 "Charity & Donations",
		Color:                "#123456",
		ExcludedFromSpending: 0,
	})
	require.NoError(t, err)
	assert.Equal(t, "Charity & Donations", newCat.Name)

	updatedCat, err := q.UpdateCategory(ctx, sqlc.UpdateCategoryParams{
		ID:                   newCat.ID,
		Name:                 "Charity & Gifts",
		Color:                "#654321",
		ExcludedFromSpending: 0,
	})
	require.NoError(t, err)
	assert.Equal(t, "Charity & Gifts", updatedCat.Name)

	err = q.DeleteCategory(ctx, newCat.ID)
	require.NoError(t, err)
	_, err = q.GetCategoryByID(ctx, newCat.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// 3. Platform CRUD
	newPlat, err := q.CreatePlatform(ctx, "GrabFood")
	require.NoError(t, err)
	assert.Equal(t, "GrabFood", newPlat.Name)

	err = q.DeletePlatform(ctx, newPlat.ID)
	require.NoError(t, err)
	_, err = q.GetPlatformByID(ctx, newPlat.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// 4. Merchant CRUD
	newMerch, err := q.CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name: "Kopi Kenangan",
	})
	require.NoError(t, err)
	assert.Equal(t, "Kopi Kenangan", newMerch.Name)

	updatedMerch, err := q.UpdateMerchant(ctx, sqlc.UpdateMerchantParams{
		ID:   newMerch.ID,
		Name: "Kopi Kenangan Mantan",
	})
	require.NoError(t, err)
	assert.Equal(t, "Kopi Kenangan Mantan", updatedMerch.Name)

	err = q.DeleteMerchant(ctx, newMerch.ID)
	require.NoError(t, err)
	_, err = q.GetMerchantByID(ctx, newMerch.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)

	// 5. CategoryRule CRUD
	foodCat, err := q.GetCategoryByName(ctx, "Food")
	require.NoError(t, err)

	newRule, err := q.CreateCategoryRule(ctx, sqlc.CreateCategoryRuleParams{
		Priority:   55,
		MatchField: "raw_description",
		Pattern:    "KOPI KENANGAN",
		CategoryID: sql.NullInt64{Int64: foodCat.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(55), newRule.Priority)
	assert.Equal(t, "KOPI KENANGAN", newRule.Pattern)

	updatedRule, err := q.UpdateCategoryRule(ctx, sqlc.UpdateCategoryRuleParams{
		ID:         newRule.ID,
		Priority:   65,
		MatchField: "raw_description",
		Pattern:    "KOPI KENANGAN INDONESIA",
		CategoryID: sql.NullInt64{Int64: foodCat.ID, Valid: true},
	})
	require.NoError(t, err)
	assert.Equal(t, int64(65), updatedRule.Priority)
	assert.Equal(t, "KOPI KENANGAN INDONESIA", updatedRule.Pattern)

	err = q.DeleteCategoryRule(ctx, newRule.ID)
	require.NoError(t, err)
	_, err = q.GetCategoryRuleByID(ctx, newRule.ID)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestQueries_ListAccountsWithLastImport(t *testing.T) {
	ctx := context.Background()
	s, err := store.Open(":memory:")
	require.NoError(t, err)
	defer s.Close()

	q := s.Queries()

	// Initial check: all 6 accounts returned, last_imported_at and imported_upto are nil
	rows, err := q.ListAccountsWithLastImport(ctx)
	require.NoError(t, err)
	require.Len(t, rows, 6)

	for _, r := range rows {
		assert.Positive(t, r.ID)
		assert.NotEmpty(t, r.Provider)
		assert.Nil(t, r.LastImportedAt, "expected nil last_imported_at for unimported account %s", r.Provider)
		assert.Nil(t, r.ImportedUpto, "expected nil imported_upto for unimported account %s", r.Provider)
	}

	// Create an import for blu (ID 1)
	imp1, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:      1,
		FileHash:       "hash_blu_1",
		PeriodStart:    sql.NullString{String: "2026-08-01", Valid: true},
		PeriodEnd:      sql.NullString{String: "2026-08-31", Valid: true},
		OpeningBalance: 10000000,
		ClosingBalance: 9000000,
	})
	require.NoError(t, err)
	assert.Positive(t, imp1.ID)

	// Create a second, more recent import for blu
	imp2, err := q.CreateImport(ctx, sqlc.CreateImportParams{
		AccountID:      1,
		FileHash:       "hash_blu_2",
		PeriodStart:    sql.NullString{String: "2026-09-01", Valid: true},
		PeriodEnd:      sql.NullString{String: "2026-09-30", Valid: true},
		OpeningBalance: 9000000,
		ClosingBalance: 8500000,
	})
	require.NoError(t, err)
	assert.Positive(t, imp2.ID)

	// Query accounts again
	rowsAfter, err := q.ListAccountsWithLastImport(ctx)
	require.NoError(t, err)
	require.Len(t, rowsAfter, 6)

	// Check Blu (index 0 / ID 1)
	bluRow := rowsAfter[0]
	assert.Equal(t, int64(1), bluRow.ID)
	assert.Equal(t, "blu", bluRow.Provider)
	assert.NotNil(t, bluRow.LastImportedAt)
	assert.Equal(t, "2026-09-30", bluRow.ImportedUpto)

	// Check Saqu (ID 5) still nil
	saquRow := rowsAfter[4]
	assert.Equal(t, int64(5), saquRow.ID)
	assert.Equal(t, "saqu", saquRow.Provider)
	assert.Nil(t, saquRow.LastImportedAt)
	assert.Nil(t, saquRow.ImportedUpto)
}
