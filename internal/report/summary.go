package report

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/categorize"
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

// GetSummary returns month- or year-at-a-glance totals, a monthly trend and the top categories
// and merchants. Spending figures come from GetBreakdown so they always match the Breakdown view.
func (s *Service) GetSummary(ctx context.Context, params gen.GetApiSummaryParams) (*gen.SummaryResponse, error) {
	bounds, err := s.store.Queries().GetTransactionDateBounds(ctx)
	if err != nil {
		return nil, fmt.Errorf("reading transaction date bounds: %w", err)
	}
	hasData := len(bounds.FirstDate) >= 7 && len(bounds.LastDate) >= 7

	var res *gen.SummaryResponse
	if params.Period != nil && *params.Period == gen.GetApiSummaryParamsPeriodYear {
		res, err = s.yearSummary(ctx, params, bounds.LastDate, hasData)
	} else {
		res, err = s.monthSummary(ctx, params, bounds.LastDate, hasData)
	}
	if err != nil {
		return nil, err
	}

	res.HasData = hasData
	if hasData {
		first := bounds.FirstDate[:7]
		latest := bounds.LastDate[:7]
		res.FirstMonth = &first
		res.LatestMonth = &latest
	}
	return res, nil
}

func (s *Service) monthSummary(ctx context.Context, params gen.GetApiSummaryParams, lastDate string, hasData bool) (*gen.SummaryResponse, error) {
	months := defaultSummaryMonths
	if params.Months != nil {
		months = *params.Months
	}
	if months < 1 || months > maxSummaryMonths {
		return nil, fmt.Errorf("months must be between 1 and %d", maxSummaryMonths)
	}

	var selected time.Time
	var err error
	switch {
	case params.Month != nil && strings.TrimSpace(*params.Month) != "":
		selected, err = time.Parse("2006-01", strings.TrimSpace(*params.Month))
		if err != nil {
			return nil, fmt.Errorf("month must be in YYYY-MM format")
		}
	case hasData:
		// Default to the latest month with data, not today: statements lag behind the calendar.
		selected, err = time.Parse("2006-01", lastDate[:7])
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

	trend, err := s.monthlyTrend(ctx, trendStart, selected, flows)
	if err != nil {
		return nil, err
	}
	current := trend[len(trend)-1]

	var prev gen.SummaryMonth
	if len(trend) >= 2 {
		prev = trend[len(trend)-2]
	} else if prev, err = s.periodTotals(ctx, previous.Format("2006-01"), previous, previous, flows); err != nil {
		return nil, err
	}

	catRes, err := s.rangeBreakdown(ctx, selected, monthEnd(selected), "cat")
	if err != nil {
		return nil, err
	}
	merchRes, err := s.rangeBreakdown(ctx, selected, monthEnd(selected), "merch")
	if err != nil {
		return nil, err
	}
	sources, err := s.incomeSources(ctx, selected, monthEnd(selected))
	if err != nil {
		return nil, err
	}

	return &gen.SummaryResponse{
		Period:        gen.SummaryResponsePeriodMonth,
		Month:         selected.Format("2006-01"),
		Current:       current,
		Previous:      prev,
		Trend:         trend,
		TopCategories: topGroups(catRes.Groups),
		TopMerchants:  topGroups(merchRes.Groups),
		IncomeSources: sources,
	}, nil
}

// yearSummary covers January through December of one year. While the latest year is still
// being imported it stops at the latest month with data, and compares against the same
// months of the previous year so a partial year is never set against a full one.
func (s *Service) yearSummary(ctx context.Context, params gen.GetApiSummaryParams, lastDate string, hasData bool) (*gen.SummaryResponse, error) {
	year := time.Now().In(wib).Year()
	var latest time.Time
	if hasData {
		var err error
		latest, err = time.Parse("2006-01", lastDate[:7])
		if err != nil {
			return nil, fmt.Errorf("parsing latest transaction month: %w", err)
		}
		year = latest.Year()
	}
	if params.Year != nil && strings.TrimSpace(*params.Year) != "" {
		y, err := time.Parse("2006", strings.TrimSpace(*params.Year))
		if err != nil {
			return nil, fmt.Errorf("year must be in YYYY format")
		}
		year = y.Year()
	}

	start := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC)
	through := time.Date(year, time.December, 1, 0, 0, 0, 0, time.UTC)
	if hasData && latest.Year() == year {
		through = latest
	}
	prevStart := start.AddDate(-1, 0, 0)
	prevThrough := through.AddDate(-1, 0, 0)

	flows, err := s.monthlyFlows(ctx, prevStart, monthEnd(through))
	if err != nil {
		return nil, err
	}

	trend, err := s.monthlyTrend(ctx, start, through, flows)
	if err != nil {
		return nil, err
	}
	current, err := s.periodTotals(ctx, start.Format("2006"), start, through, flows)
	if err != nil {
		return nil, err
	}
	prev, err := s.periodTotals(ctx, prevStart.Format("2006"), prevStart, prevThrough, flows)
	if err != nil {
		return nil, err
	}

	catRes, err := s.rangeBreakdown(ctx, start, monthEnd(through), "cat")
	if err != nil {
		return nil, err
	}
	merchRes, err := s.rangeBreakdown(ctx, start, monthEnd(through), "merch")
	if err != nil {
		return nil, err
	}
	sources, err := s.incomeSources(ctx, start, monthEnd(through))
	if err != nil {
		return nil, err
	}

	throughMonth := through.Format("2006-01")
	avg := current.SpendMinor / int64(len(trend))
	return &gen.SummaryResponse{
		Period:                   gen.SummaryResponsePeriodYear,
		Month:                    start.Format("2006"),
		ThroughMonth:             &throughMonth,
		AverageMonthlySpendMinor: &avg,
		Current:                  current,
		Previous:                 prev,
		Trend:                    trend,
		TopCategories:            topGroups(catRes.Groups),
		TopMerchants:             topGroups(merchRes.Groups),
		IncomeSources:            sources,
	}, nil
}

// incomeSources groups income between from and to (inclusive) by sender, biggest first.
// It uses the same rule as the Income figure (kind income, amount > 0), so the shares
// add up to the period's income.
func (s *Service) incomeSources(ctx context.Context, from, to time.Time) ([]gen.IncomeSource, error) {
	rows, err := s.store.Queries().ListTransactionsWithEnrichmentByDateRange(ctx, sqlc.ListTransactionsWithEnrichmentByDateRangeParams{
		PostedAt:   from.Format("2006-01-02"),
		PostedAt_2: to.Format("2006-01-02"),
	})
	if err != nil {
		return nil, fmt.Errorf("listing transactions for income sources: %w", err)
	}

	type acc struct {
		amount int64
		count  int
	}
	bySender := map[string]*acc{}
	var total int64
	for _, row := range rows {
		if !row.EnrichmentKind.Valid || strings.TrimSpace(row.EnrichmentKind.String) != "income" || row.AmountMinor <= 0 {
			continue
		}
		key := categorize.IncomeSender(row.RawDescription, row.CounterpartyName, row.CounterpartyBank, row.CounterpartyAccount)
		a, ok := bySender[key]
		if !ok {
			a = &acc{}
			bySender[key] = a
		}
		a.amount += row.AmountMinor
		a.count++
		total += row.AmountMinor
	}

	sources := make([]gen.IncomeSource, 0, len(bySender))
	for key, a := range bySender {
		var share float64
		if total > 0 {
			share = float64(a.amount) / float64(total) * 100
		}
		sources = append(sources, gen.IncomeSource{
			Key:              key,
			AmountMinor:      a.amount,
			SharePercentage:  share,
			TransactionCount: a.count,
		})
	}
	sort.Slice(sources, func(i, j int) bool {
		if sources[i].AmountMinor != sources[j].AmountMinor {
			return sources[i].AmountMinor > sources[j].AmountMinor
		}
		return sources[i].Key < sources[j].Key
	})
	if len(sources) > summaryTopN {
		sources = sources[:summaryTopN]
	}
	return sources, nil
}

// monthlyTrend returns one SummaryMonth per calendar month from first through last (inclusive).
func (s *Service) monthlyTrend(ctx context.Context, first, last time.Time, flows map[string]monthFlows) ([]gen.SummaryMonth, error) {
	var trend []gen.SummaryMonth
	for m := first; !m.After(last); m = m.AddDate(0, 1, 0) {
		t, err := s.periodTotals(ctx, m.Format("2006-01"), m, m, flows)
		if err != nil {
			return nil, err
		}
		trend = append(trend, t)
	}
	return trend, nil
}

// periodTotals sums the months firstMonth through lastMonth (both month starts) under label.
func (s *Service) periodTotals(ctx context.Context, label string, firstMonth, lastMonth time.Time, flows map[string]monthFlows) (gen.SummaryMonth, error) {
	res, err := s.rangeBreakdown(ctx, firstMonth, monthEnd(lastMonth), "cat")
	if err != nil {
		return gen.SummaryMonth{}, err
	}
	var income, saved int64
	for m := firstMonth; !m.After(lastMonth); m = m.AddDate(0, 1, 0) {
		f := flows[m.Format("2006-01")]
		income += f.income
		saved += f.saved
	}
	return gen.SummaryMonth{
		Month:            label,
		SpendMinor:       res.TotalSpend,
		IncomeMinor:      income,
		SavedMinor:       saved,
		NetMinor:         income - res.TotalSpend,
		TransactionCount: res.TransactionCount,
	}, nil
}

// rangeBreakdown runs the standard breakdown (one-offs excluded) between two dates, inclusive.
func (s *Service) rangeBreakdown(ctx context.Context, from, to time.Time, level string) (*gen.BreakdownResponse, error) {
	lvl := gen.GetApiBreakdownParamsLevel(level)
	res, err := s.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  openapi_types.Date{Time: from},
		To:    openapi_types.Date{Time: to},
		Level: &lvl,
	})
	if err != nil {
		return nil, fmt.Errorf("breakdown for %s to %s: %w", from.Format("2006-01-02"), to.Format("2006-01-02"), err)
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
	return strings.Contains(upper, "BLUSAVING") || strings.Contains(upper, "SAVING") || strings.Contains(upper, "BLUDEPOSIT")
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
