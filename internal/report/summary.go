package report

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
	openapi_types "github.com/oapi-codegen/runtime/types"
)

const (
	defaultSummaryMonths = 6
	maxSummaryMonths     = 24
	summaryTopN          = 5
)

// wib is the statements' local timezone, used only to pick "this month" when there is no data yet.
var wib = time.FixedZone("WIB", 7*60*60)

// monthFlows holds the non-spending figures of one month.
type monthFlows struct {
	income int64
	saved  int64
}

// GetSummary returns month-at-a-glance totals, a monthly trend and the top categories and merchants.
// Spending figures come from GetBreakdown so they always match the Breakdown view.
func (s *Service) GetSummary(ctx context.Context, params gen.GetApiSummaryParams) (*gen.SummaryResponse, error) {
	months := defaultSummaryMonths
	if params.Months != nil {
		months = *params.Months
	}
	if months < 1 || months > maxSummaryMonths {
		return nil, fmt.Errorf("months must be between 1 and %d", maxSummaryMonths)
	}

	bounds, err := s.store.Queries().GetTransactionDateBounds(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading transaction date bounds: %w", err)
	}
	hasData := len(bounds.FirstDate) >= 7 && len(bounds.LastDate) >= 7

	var selected time.Time
	switch {
	case params.Month != nil && strings.TrimSpace(*params.Month) != "":
		selected, err = time.Parse("2006-01", strings.TrimSpace(*params.Month))
		if err != nil {
			return nil, fmt.Errorf("month must be in YYYY-MM format")
		}
	case hasData:
		// Default to the latest month with data, not today: statements lag behind the calendar.
		selected, err = time.Parse("2006-01", bounds.LastDate[:7])
		if err != nil {
			return nil, fmt.Errorf("parsing latest transaction month: %w", err)
		}
	default:
		now := time.Now().In(wib)
		selected = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	}

	trendStart := selected.AddDate(0, -(months - 1), 0)
	previous := selected.AddDate(0, -1, 0)
	rangeStart := trendStart
	if previous.Before(rangeStart) {
		rangeStart = previous
	}

	flows, err := s.monthlyFlows(ctx, rangeStart, monthEnd(selected))
	if err != nil {
		return nil, err
	}

	totals := func(m time.Time) (gen.SummaryMonth, error) {
		res, err := s.monthBreakdown(ctx, m, "cat")
		if err != nil {
			return gen.SummaryMonth{}, err
		}
		key := m.Format("2006-01")
		f := flows[key]
		return gen.SummaryMonth{
			Month:            key,
			SpendMinor:       res.TotalSpend,
			IncomeMinor:      f.income,
			SavedMinor:       f.saved,
			NetMinor:         f.income - res.TotalSpend,
			TransactionCount: res.TransactionCount,
		}, nil
	}

	trend := make([]gen.SummaryMonth, 0, months)
	for m := trendStart; !m.After(selected); m = m.AddDate(0, 1, 0) {
		t, err := totals(m)
		if err != nil {
			return nil, err
		}
		trend = append(trend, t)
	}
	current := trend[len(trend)-1]

	var prev gen.SummaryMonth
	if len(trend) >= 2 {
		prev = trend[len(trend)-2]
	} else if prev, err = totals(previous); err != nil {
		return nil, err
	}

	catRes, err := s.monthBreakdown(ctx, selected, "cat")
	if err != nil {
		return nil, err
	}
	merchRes, err := s.monthBreakdown(ctx, selected, "merch")
	if err != nil {
		return nil, err
	}

	res := &gen.SummaryResponse{
		Month:         selected.Format("2006-01"),
		HasData:       hasData,
		Current:       current,
		Previous:      prev,
		Trend:         trend,
		TopCategories: topGroups(catRes.Groups),
		TopMerchants:  topGroups(merchRes.Groups),
	}
	if hasData {
		first := bounds.FirstDate[:7]
		latest := bounds.LastDate[:7]
		res.FirstMonth = &first
		res.LatestMonth = &latest
	}
	return res, nil
}

// monthBreakdown runs the standard breakdown (one-offs excluded) over a whole calendar month.
func (s *Service) monthBreakdown(ctx context.Context, month time.Time, level string) (*gen.BreakdownResponse, error) {
	lvl := gen.GetApiBreakdownParamsLevel(level)
	res, err := s.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  openapi_types.Date{Time: month},
		To:    openapi_types.Date{Time: monthEnd(month)},
		Level: &lvl,
	})
	if err != nil {
		return nil, fmt.Errorf("breakdown for %s: %w", month.Format("2006-01"), err)
	}
	return res, nil
}

// monthlyFlows sums income and net savings per YYYY-MM between from and to (inclusive).
func (s *Service) monthlyFlows(ctx context.Context, from, to time.Time) (map[string]monthFlows, error) {
	rows, err := s.store.Queries().ListTransactionsWithEnrichmentByDateRange(ctx, sqlc.ListTransactionsWithEnrichmentByDateRangeParams{
		PostedAt:   from.Format("2006-01-02"),
		PostedAt_2: to.Format("2006-01-02"),
	})
	if err != nil {
		return nil, fmt.Errorf("listing transactions for summary: %w", err)
	}

	flows := make(map[string]monthFlows)
	for _, row := range rows {
		if len(row.PostedAt) < 7 {
			continue
		}
		key := row.PostedAt[:7]
		kind := ""
		if row.EnrichmentKind.Valid {
			kind = strings.TrimSpace(row.EnrichmentKind.String)
		}
		f := flows[key]
		switch kind {
		case "income":
			if row.AmountMinor > 0 {
				f.income += row.AmountMinor
			}
		case "internal_transfer":
			// Same savings rule as GetNotCounted: deposits add, withdrawals subtract.
			if isSavingsTransfer(row.RawDescription) {
				f.saved -= row.AmountMinor
			}
		}
		flows[key] = f
	}
	return flows, nil
}

func isSavingsTransfer(description string) bool {
	upper := strings.ToUpper(description)
	return strings.Contains(upper, "BLUSAVING") || strings.Contains(upper, "SAVING")
}

func topGroups(groups []gen.BreakdownGroup) []gen.BreakdownGroup {
	if len(groups) > summaryTopN {
		groups = groups[:summaryTopN]
	}
	out := make([]gen.BreakdownGroup, len(groups))
	copy(out, groups)
	return out
}

// monthEnd returns the last day of the month that starts at m.
func monthEnd(m time.Time) time.Time {
	return m.AddDate(0, 1, -1)
}
