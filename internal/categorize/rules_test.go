package categorize

import (
	"context"
	"database/sql"
	"testing"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func TestExtractGoFoodMerchant(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{
			input:    "Pembayaran dengan Jago · Pay - GO-FOOD Nuju Coffee, Jl. Radio Dalam",
			expected: "Nuju Coffee",
		},
		{
			input:    "GO-FOOD · Nuju Coffee",
			expected: "Nuju Coffee",
		},
		{
			input:    "GO-FOOD Mie Gacoan, Tebet | 12345",
			expected: "Mie Gacoan",
		},
		{
			input:    "Pembayaran QRIS | Shopee Indonesia",
			expected: "",
		},
		{
			input:    "GO-FOOD Point Coffee",
			expected: "Point Coffee",
		},
	}

	for _, tt := range tests {
		got := ExtractGoFoodMerchant(tt.input)
		if got != tt.expected {
			t.Errorf("ExtractGoFoodMerchant(%q) = %q; want %q", tt.input, got, tt.expected)
		}
	}
}

func TestCategorizer_Match(t *testing.T) {
	c := NewCategorizer(nil)
	ctx := context.Background()

	rules := []sqlc.CategoryRule{
		{
			ID:         1,
			Priority:   100,
			MatchField: "raw_description",
			Pattern:    "GO-FOOD",
			CategoryID: sql.NullInt64{Int64: 10, Valid: true},
			PlatformID: sql.NullInt64{Int64: 20, Valid: true},
		},
		{
			ID:         2,
			Priority:   50,
			MatchField: "raw_description",
			Pattern:    "Indomaret",
			CategoryID: sql.NullInt64{Int64: 11, Valid: true},
			PlatformID: sql.NullInt64{Int64: 21, Valid: true},
		},
	}

	catMap := map[string]int64{
		"Food":                10,
		"Groceries":           11,
		"Transfers to people": 12,
		"Uncategorized":       99,
	}
	platMap := map[string]int64{
		"GoFood":    20,
		"Indomaret": 21,
	}

	// 1. Direct rule match
	res := c.Match(ctx, "Klik Indomaret | BLU1234", "", rules, catMap, platMap)
	if !res.CategoryID.Valid || res.CategoryID.Int64 != 11 {
		t.Fatalf("expected CategoryID 11 for Indomaret, got %v", res.CategoryID)
	}

	// 2. Transfer to person fallback
	res2 := c.Match(ctx, "Transfer ke PAYEE A | BCA | 123", "PAYEE A", rules, catMap, platMap)
	if !res2.CategoryID.Valid || res2.CategoryID.Int64 != 12 {
		t.Fatalf("expected CategoryID 12 for transfer to person, got %v", res2.CategoryID)
	}
	if res2.MerchantName != "PAYEE A" {
		t.Errorf("expected merchant PAYEE A, got %q", res2.MerchantName)
	}

	// 3. Uncategorized fallback
	res3 := c.Match(ctx, "Unknown random transaction", "", rules, catMap, platMap)
	if !res3.CategoryID.Valid || res3.CategoryID.Int64 != 99 {
		t.Fatalf("expected CategoryID 99 for unknown, got %v", res3.CategoryID)
	}
}

