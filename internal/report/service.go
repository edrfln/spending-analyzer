package report

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Service provides aggregated spending breakdowns and excluded transaction reports.
type Service struct {
	store *store.Store
}

// NewService creates a new report Service.
func NewService(st *store.Store) *Service {
	return &Service{store: st}
}

type pathFilter struct {
	level string // "cat", "plat", "merch"
	value string
}

func parsePath(p string) []pathFilter {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return nil
	}
	parts := strings.Split(trimmed, ",")
	var filters []pathFilter
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		idx := strings.Index(part, ":")
		if idx != -1 {
			prefix := strings.TrimSpace(strings.ToLower(part[:idx]))
			if prefix == "cat" || prefix == "plat" || prefix == "merch" {
				val := strings.TrimSpace(part[idx+1:])
				filters = append(filters, pathFilter{level: prefix, value: val})
				continue
			}
		}
		// If part does not have a valid level prefix, append to previous filter's value (e.g. "no platform")
		if len(filters) > 0 {
			filters[len(filters)-1].value += ", " + part
		}
	}
	return filters
}

func resolveLevel(explicitLevel *gen.GetApiBreakdownParamsLevel, filters []pathFilter) string {
	if explicitLevel != nil && *explicitLevel != "" {
		lvl := strings.ToLower(string(*explicitLevel))
		if lvl == "cat" || lvl == "plat" || lvl == "merch" {
			return lvl
		}
	}
	if len(filters) == 0 {
		return "cat"
	}
	last := filters[len(filters)-1].level
	if last == "cat" {
		return "plat"
	}
	if last == "plat" {
		return "merch"
	}
	return "merch"
}

func matchesPath(row sqlc.ListTransactionsWithEnrichmentByDateRangeRow, filters []pathFilter) bool {
	for _, f := range filters {
		switch f.level {
		case "cat":
			catName := "Uncategorized"
			if row.CategoryName.Valid && row.CategoryName.String != "" {
				catName = row.CategoryName.String
			}
			if !strings.EqualFold(catName, f.value) {
				return false
			}
		case "plat":
			platName := ""
			if row.PlatformName.Valid {
				platName = strings.TrimSpace(row.PlatformName.String)
			}
			if strings.EqualFold(f.value, "Direct, no platform") || strings.EqualFold(f.value, "Direct") || f.value == "" {
				if platName != "" {
					return false
				}
			} else {
				if !strings.EqualFold(platName, f.value) {
					return false
				}
			}
		case "merch":
			merchName := ""
			if row.MerchantName.Valid && strings.TrimSpace(row.MerchantName.String) != "" {
				merchName = strings.TrimSpace(row.MerchantName.String)
			} else if strings.TrimSpace(row.CounterpartyName) != "" {
				merchName = strings.TrimSpace(row.CounterpartyName)
			} else {
				merchName = categorize.CleanDescription(row.RawDescription)
			}
			if !strings.EqualFold(merchName, f.value) {
				return false
			}
		}
	}
	return true
}

func extractGroupKey(row sqlc.ListTransactionsWithEnrichmentByDateRangeRow, level string) string {
	switch level {
	case "cat":
		if row.CategoryName.Valid && strings.TrimSpace(row.CategoryName.String) != "" {
			return strings.TrimSpace(row.CategoryName.String)
		}
		return "Uncategorized"
	case "plat":
		if row.PlatformName.Valid && strings.TrimSpace(row.PlatformName.String) != "" {
			return strings.TrimSpace(row.PlatformName.String)
		}
		return "Direct, no platform"
	case "merch":
		if row.MerchantName.Valid && strings.TrimSpace(row.MerchantName.String) != "" {
			return strings.TrimSpace(row.MerchantName.String)
		}
		if strings.TrimSpace(row.CounterpartyName) != "" {
			return strings.TrimSpace(row.CounterpartyName)
		}
		// Strip reference numbers so repeat payments to the same place group together.
		return categorize.CleanDescription(row.RawDescription)
	default:
		if row.CategoryName.Valid && strings.TrimSpace(row.CategoryName.String) != "" {
			return strings.TrimSpace(row.CategoryName.String)
		}
		return "Uncategorized"
	}
}

type groupAccumulator struct {
	key              string
	amountMinor      int64
	transactionCount int
	catCounts        map[string]int
	catColors        map[string]string
}

// GetBreakdown calculates spending aggregated by category, platform, or merchant.
func (s *Service) GetBreakdown(ctx context.Context, params gen.GetApiBreakdownParams) (*gen.BreakdownResponse, error) {
	fromStr := params.From.Time.Format("2006-01-02")
	toStr := params.To.Time.Format("2006-01-02")
	if fromStr > toStr {
		return nil, fmt.Errorf("from date (%s) must be before or equal to to date (%s)", fromStr, toStr)
	}

	var filters []pathFilter
	if params.Path != nil {
		filters = parsePath(*params.Path)
	}
	level := resolveLevel(params.Level, filters)

	includeOneoffs := false
	if params.IncludeOneoffs != nil {
		includeOneoffs = *params.IncludeOneoffs
	}

	// 1. Fetch fees to fold into parent transactions
	fees, err := s.store.Queries().ListFeeTransactions(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing fee transactions: %w", err)
	}
	feeMap := make(map[int64]int64)
	for _, f := range fees {
		if f.ParentTransactionID.Valid && f.ParentTransactionID.Int64 > 0 {
			feeMap[f.ParentTransactionID.Int64] += int64(math.Abs(float64(f.AmountMinor)))
		}
	}

	// 2. Query transactions in date range
	rows, err := s.store.Queries().ListTransactionsWithEnrichmentByDateRange(ctx, sqlc.ListTransactionsWithEnrichmentByDateRangeParams{
		PostedAt:   fromStr,
		PostedAt_2: toStr,
	})
	if err != nil {
		return nil, fmt.Errorf("listing transactions for date range: %w", err)
	}

	var totalSpend int64
	var txCount int
	var oneoffsTotal int64
	var notCountedTotal int64

	groupsMap := make(map[string]*groupAccumulator)

	for _, row := range rows {
		kind := "spend"
		if row.EnrichmentKind.Valid && strings.TrimSpace(row.EnrichmentKind.String) != "" {
			kind = strings.TrimSpace(row.EnrichmentKind.String)
		}
		rawAmt := int64(math.Abs(float64(row.AmountMinor)))

		if kind == "spend" {
			folded := rawAmt + feeMap[row.ID]
			isOneoff := row.IsOneOff.Valid && row.IsOneOff.Int64 == 1
			if isOneoff {
				oneoffsTotal += folded
			}
			if isOneoff && !includeOneoffs {
				continue
			}

			if !matchesPath(row, filters) {
				continue
			}

			totalSpend += folded
			txCount++

			k := extractGroupKey(row, level)
			g, ok := groupsMap[k]
			if !ok {
				g = &groupAccumulator{
					key:       k,
					catCounts: make(map[string]int),
					catColors: make(map[string]string),
				}
				groupsMap[k] = g
			}
			g.amountMinor += folded
			g.transactionCount++

			catName := "Uncategorized"
			catColor := "#9E9E9E"
			if row.CategoryName.Valid && strings.TrimSpace(row.CategoryName.String) != "" {
				catName = strings.TrimSpace(row.CategoryName.String)
			}
			if row.CategoryColor.Valid && strings.TrimSpace(row.CategoryColor.String) != "" {
				catColor = strings.TrimSpace(row.CategoryColor.String)
			}
			g.catCounts[catName]++
			g.catColors[catName] = catColor

		} else {
			// Excluded from spend: accumulate into not_counted_total
			if kind == "internal_transfer" || kind == "untracked_transfer" {
				if row.AmountMinor < 0 {
					notCountedTotal += rawAmt + feeMap[row.ID]
				}
			} else if kind == "cashback" || kind == "interest" {
				if row.AmountMinor > 0 {
					notCountedTotal += rawAmt
				}
			} else if kind == "tax" {
				notCountedTotal += rawAmt
			}
		}
	}

	if !includeOneoffs {
		notCountedTotal += oneoffsTotal
	}

	// 3. Finalize groups
	var groups []gen.BreakdownGroup
	for _, g := range groupsMap {
		// Determine dominant category and color
		dominantCat := "Uncategorized"
		dominantColor := "#9E9E9E"
		maxCount := -1
		for cName, cCount := range g.catCounts {
			if cCount > maxCount || (cCount == maxCount && cName < dominantCat) {
				maxCount = cCount
				dominantCat = cName
				dominantColor = g.catColors[cName]
			}
		}

		var share float64
		if totalSpend > 0 {
			share = (float64(g.amountMinor) / float64(totalSpend)) * 100.0
		}

		groups = append(groups, gen.BreakdownGroup{
			Key:              g.key,
			CategoryName:     dominantCat,
			CategoryColor:    dominantColor,
			AmountMinor:      g.amountMinor,
			SharePercentage:  share,
			TransactionCount: g.transactionCount,
		})
	}

	// Sort groups by amount_minor desc, key asc
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].AmountMinor != groups[j].AmountMinor {
			return groups[i].AmountMinor > groups[j].AmountMinor
		}
		return groups[i].Key < groups[j].Key
	})

	if groups == nil {
		groups = []gen.BreakdownGroup{}
	}

	res := &gen.BreakdownResponse{
		TotalSpend:       totalSpend,
		TransactionCount: txCount,
		Groups:           groups,
		NotCountedTotal:  notCountedTotal,
		OneoffsTotal:     &oneoffsTotal,
	}

	// 4. Comparison against prior equal period if requested
	if params.Compare != nil && *params.Compare {
		fromDate := params.From.Time
		toDate := params.To.Time
		days := int(math.Round(toDate.Sub(fromDate).Hours()/24.0)) + 1
		if days < 1 {
			days = 1
		}
		prevToDate := fromDate.AddDate(0, 0, -1)
		prevFromDate := prevToDate.AddDate(0, 0, -(days - 1))

		compareFalse := false
		prevParams := gen.GetApiBreakdownParams{
			From:           openapi_types.Date{Time: prevFromDate},
			To:             openapi_types.Date{Time: prevToDate},
			Level:          params.Level,
			Path:           params.Path,
			IncludeOneoffs: params.IncludeOneoffs,
			Compare:        &compareFalse,
		}

		prevRes, err := s.GetBreakdown(ctx, prevParams)
		if err == nil && prevRes != nil {
			prevTotal := prevRes.TotalSpend
			res.PreviousTotalSpend = &prevTotal

			if prevTotal > 0 {
				pct := (float64(totalSpend-prevTotal) / float64(prevTotal)) * 100.0
				res.PercentageChange = &pct
			}

			prevGroupsMap := make(map[string]gen.BreakdownGroup)
			for _, pg := range prevRes.Groups {
				prevGroupsMap[pg.Key] = pg
			}

			for i := range res.Groups {
				k := res.Groups[i].Key
				if pg, ok := prevGroupsMap[k]; ok {
					deltaAmt := res.Groups[i].AmountMinor - pg.AmountMinor
					res.Groups[i].DeltaAmountMinor = &deltaAmt
					if pg.AmountMinor > 0 {
						deltaPct := (float64(deltaAmt) / float64(pg.AmountMinor)) * 100.0
						res.Groups[i].DeltaPercentage = &deltaPct
					}
				} else {
					deltaAmt := res.Groups[i].AmountMinor
					res.Groups[i].DeltaAmountMinor = &deltaAmt
				}
			}
		}
	}

	return res, nil
}

// GetNotCounted calculates the breakdown of transactions excluded from spending.
func (s *Service) GetNotCounted(ctx context.Context, params gen.GetApiNotCountedParams) (*gen.NotCountedResponse, error) {
	fromStr := params.From.Time.Format("2006-01-02")
	toStr := params.To.Time.Format("2006-01-02")
	if fromStr > toStr {
		return nil, fmt.Errorf("from date (%s) must be before or equal to to date (%s)", fromStr, toStr)
	}

	fees, err := s.store.Queries().ListFeeTransactions(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing fees: %w", err)
	}
	feeMap := make(map[int64]int64)
	for _, f := range fees {
		if f.ParentTransactionID.Valid && f.ParentTransactionID.Int64 > 0 {
			feeMap[f.ParentTransactionID.Int64] += int64(math.Abs(float64(f.AmountMinor)))
		}
	}

	rows, err := s.store.Queries().ListTransactionsWithEnrichmentByDateRange(ctx, sqlc.ListTransactionsWithEnrichmentByDateRangeParams{
		PostedAt:   fromStr,
		PostedAt_2: toStr,
	})
	if err != nil {
		return nil, fmt.Errorf("listing transactions: %w", err)
	}

	type ncAcc struct {
		title string
		kind  string
		amt   int64
		count int
	}

	itemsMap := make(map[string]*ncAcc)

	for _, row := range rows {
		kind := "spend"
		if row.EnrichmentKind.Valid && strings.TrimSpace(row.EnrichmentKind.String) != "" {
			kind = strings.TrimSpace(row.EnrichmentKind.String)
		}
		rawAmt := int64(math.Abs(float64(row.AmountMinor)))

		// 1. One-offs
		if kind == "spend" {
			if row.IsOneOff.Valid && row.IsOneOff.Int64 == 1 {
				folded := rawAmt + feeMap[row.ID]
				accKey := "one_off:Excluded one-offs"
				if _, ok := itemsMap[accKey]; !ok {
					itemsMap[accKey] = &ncAcc{title: "Excluded one-offs", kind: "one_off"}
				}
				itemsMap[accKey].amt += folded
				itemsMap[accKey].count++
			}
			continue
		}

		// 2. Non-spend movements
		switch kind {
		case "internal_transfer":
			if row.AmountMinor >= 0 {
				continue // Count outgoing / debit side only
			}
			folded := rawAmt + feeMap[row.ID]
			descUpper := strings.ToUpper(row.RawDescription)
			title := "Internal transfers"
			if strings.Contains(descUpper, "BLUSAVING") || strings.Contains(descUpper, "SAVING") {
				title = "bluSaving"
			} else if strings.Contains(descUpper, "BLUDEPOSIT") {
				title = "bluDeposit"
			} else if strings.Contains(descUpper, "UANG KANTONG") || strings.Contains(strings.ToUpper(row.CounterpartyName), "ANTAR KANTONG") {
				title = "Jago pockets"
			} else if strings.TrimSpace(row.CounterpartyBank) != "" {
				title = fmt.Sprintf("To %s", strings.TrimSpace(row.CounterpartyBank))
			} else if strings.TrimSpace(row.CounterpartyName) != "" {
				title = fmt.Sprintf("To %s", strings.TrimSpace(row.CounterpartyName))
			}
			accKey := "internal_transfer:" + title
			if _, ok := itemsMap[accKey]; !ok {
				itemsMap[accKey] = &ncAcc{title: title, kind: "internal_transfer"}
			}
			itemsMap[accKey].amt += folded
			itemsMap[accKey].count++

		case "untracked_transfer":
			if row.AmountMinor >= 0 {
				continue
			}
			folded := rawAmt + feeMap[row.ID]
			descUpper := strings.ToUpper(row.RawDescription)
			title := "Untracked transfers"
			if strings.Contains(descUpper, "GOPAY") {
				title = "GoPay top-ups"
			} else if strings.Contains(descUpper, "VALAS") {
				title = "Foreign currency purchases"
			} else if strings.Contains(descUpper, "TOP UP") {
				title = "E-wallet & e-money top-ups"
			} else if strings.TrimSpace(row.CounterpartyBank) != "" {
				title = fmt.Sprintf("To %s (untracked)", strings.TrimSpace(row.CounterpartyBank))
			}
			accKey := "untracked_transfer:" + title
			if _, ok := itemsMap[accKey]; !ok {
				itemsMap[accKey] = &ncAcc{title: title, kind: "untracked_transfer"}
			}
			itemsMap[accKey].amt += folded
			itemsMap[accKey].count++

		case "cashback":
			if row.AmountMinor > 0 {
				title := "Cashback"
				accKey := "cashback:" + title
				if _, ok := itemsMap[accKey]; !ok {
					itemsMap[accKey] = &ncAcc{title: title, kind: "cashback"}
				}
				itemsMap[accKey].amt += rawAmt
				itemsMap[accKey].count++
			}

		case "interest":
			if row.AmountMinor > 0 {
				title := "Interest earned"
				accKey := "interest:" + title
				if _, ok := itemsMap[accKey]; !ok {
					itemsMap[accKey] = &ncAcc{title: title, kind: "interest"}
				}
				itemsMap[accKey].amt += rawAmt
				itemsMap[accKey].count++
			}

		case "tax":
			title := "Taxes"
			accKey := "tax:" + title
			if _, ok := itemsMap[accKey]; !ok {
				itemsMap[accKey] = &ncAcc{title: title, kind: "tax"}
			}
			itemsMap[accKey].amt += rawAmt
			itemsMap[accKey].count++
		}
	}

	var items []gen.NotCountedItem
	var totalMinor int64

	for _, acc := range itemsMap {
		items = append(items, gen.NotCountedItem{
			Title:       acc.title,
			AmountMinor: acc.amt,
			Count:       acc.count,
			Kind:        acc.kind,
		})
		totalMinor += acc.amt
	}

	// Sort items by amount_minor desc, title asc
	sort.Slice(items, func(i, j int) bool {
		if items[i].AmountMinor != items[j].AmountMinor {
			return items[i].AmountMinor > items[j].AmountMinor
		}
		return items[i].Title < items[j].Title
	})

	if items == nil {
		items = []gen.NotCountedItem{}
	}

	return &gen.NotCountedResponse{
		TotalMinor: totalMinor,
		Items:      items,
	}, nil
}
