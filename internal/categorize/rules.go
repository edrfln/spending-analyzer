package categorize

import (
	"context"
	"database/sql"
	"strings"

	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Categorizer applies priority-ordered rules to spend transactions.
type Categorizer struct {
	store *store.Store
}

// NewCategorizer creates a new Categorizer.
func NewCategorizer(st *store.Store) *Categorizer {
	return &Categorizer{store: st}
}

// MatchResult represents the category, platform, and merchant determined for a transaction.
type MatchResult struct {
	CategoryID   sql.NullInt64
	PlatformID   sql.NullInt64
	MerchantID   sql.NullInt64
	MerchantName string
	RuleID       sql.NullInt64
	KindOverride string
}

// ExtractGoFoodMerchant extracts the merchant name from a GO-FOOD description.
// Rule: For GO-FOOD, merchant = text after "GO-FOOD" up to the first comma.
func ExtractGoFoodMerchant(desc string) string {
	idx := strings.Index(strings.ToUpper(desc), "GO-FOOD")
	if idx == -1 {
		return ""
	}
	after := desc[idx+len("GO-FOOD"):]
	// Trim common separators like " · ", " - ", " : ", " | ", spaces
	after = strings.TrimLeft(after, " ·-—:| \t")
	if commaIdx := strings.Index(after, ","); commaIdx != -1 {
		after = after[:commaIdx]
	}
	if pipeIdx := strings.Index(after, "|"); pipeIdx != -1 {
		after = after[:pipeIdx]
	}
	return strings.TrimSpace(after)
}

// Match evaluates rules against a transaction.
func (c *Categorizer) Match(
	ctx context.Context,
	rawDesc string,
	counterpartyName string,
	rules []sqlc.CategoryRule,
	catMap map[string]int64,
	platMap map[string]int64,
) MatchResult {
	normDesc := strings.ToLower(rawDesc)
	normCounterparty := strings.ToLower(counterpartyName)

	var res MatchResult

	// 1. Evaluate user/seed rules in priority order
	for _, r := range rules {
		pattern := strings.ToLower(strings.TrimSpace(r.Pattern))
		if pattern == "" {
			continue
		}

		matched := false
		switch strings.ToLower(r.MatchField) {
		case "counterparty_name":
			matched = strings.Contains(normCounterparty, pattern)
		default: // "raw_description" or general
			matched = strings.Contains(normDesc, pattern) || (normCounterparty != "" && strings.Contains(normCounterparty, pattern))
		}

		if matched {
			res.RuleID = sql.NullInt64{Int64: r.ID, Valid: true}
			res.CategoryID = r.CategoryID
			res.PlatformID = r.PlatformID
			res.MerchantID = r.MerchantID
			if r.KindOverride.Valid && r.KindOverride.String != "" {
				res.KindOverride = r.KindOverride.String
			}

			// Special handling for GO-FOOD merchant extraction
			if strings.EqualFold(r.Pattern, "GO-FOOD") || strings.Contains(normDesc, "go-food") {
				if merchName := ExtractGoFoodMerchant(rawDesc); merchName != "" {
					res.MerchantName = merchName
					// If merchant doesn't have an ID, resolve or create it
					if mID := c.resolveOrCreateMerchant(ctx, merchName, r.CategoryID, r.PlatformID); mID > 0 {
						res.MerchantID = sql.NullInt64{Int64: mID, Valid: true}
					}
				}
			}
			return res
		}
	}

	// 2. Fallback: Transfer to someone else -> "Transfers to people"
	if strings.HasPrefix(strings.TrimSpace(rawDesc), "Transfer ke ") || strings.Contains(normDesc, "transfer ke ") {
		if catID, ok := catMap["Transfers to people"]; ok {
			res.CategoryID = sql.NullInt64{Int64: catID, Valid: true}
			// Use counterparty name as merchant if available
			merch := counterpartyName
			if merch == "" {
				// extract from "Transfer ke <NAME> | ..."
				parts := strings.Split(rawDesc, "|")
				first := strings.TrimSpace(parts[0])
				merch = strings.TrimPrefix(first, "Transfer ke ")
				merch = strings.TrimPrefix(merch, "transfer ke ")
			}
			merch = strings.TrimSpace(merch)
			if merch != "" {
				res.MerchantName = merch
				if mID := c.resolveOrCreateMerchant(ctx, merch, res.CategoryID, sql.NullInt64{}); mID > 0 {
					res.MerchantID = sql.NullInt64{Int64: mID, Valid: true}
				}
			}
			return res
		}
	}

	// 3. Fallback: Uncategorized
	if uncatID, ok := catMap["Uncategorized"]; ok {
		res.CategoryID = sql.NullInt64{Int64: uncatID, Valid: true}
	}

	return res
}

func (c *Categorizer) resolveOrCreateMerchant(
	ctx context.Context,
	name string,
	defCat sql.NullInt64,
	defPlat sql.NullInt64,
) int64 {
	name = strings.TrimSpace(name)
	if name == "" || c.store == nil {
		return 0
	}

	m, err := c.store.Queries().GetMerchantByName(ctx, name)
	if err == nil {
		return m.ID
	}

	newM, err := c.store.Queries().CreateMerchant(ctx, sqlc.CreateMerchantParams{
		Name:              name,
		DefaultCategoryID: defCat,
		DefaultPlatformID: defPlat,
	})
	if err == nil {
		return newM.ID
	}

	return 0
}

