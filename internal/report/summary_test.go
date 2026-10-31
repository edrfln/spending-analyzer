package report_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/report"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func strPtr(s string) *string { return &s }
func intPtr(i int) *int       { return &i }

func TestReport_Summary_DefaultsToLatestMonthWithData(t *testing.T) {
	_, svc := setupReportTestRig(t)

	res, err := svc.GetSummary(context.Background(), gen.GetApiSummaryParams{})
	require.NoError(t, err)

	// Fixtures only cover September 2026, so that is the default regardless of today's date.
	assert.True(t, res.HasData)
	assert.Equal(t, "2026-09", res.Month)
	require.NotNil(t, res.FirstMonth)
	require.NotNil(t, res.LatestMonth)
	assert.Equal(t, "2026-09", *res.FirstMonth)
	assert.Equal(t, "2026-09", *res.LatestMonth)
	assert.Equal(t, "2026-09", res.Current.Month)
	assert.Equal(t, "2026-08", res.Previous.Month)
}

func TestReport_Summary_SpendMatchesBreakdown(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	res, err := svc.GetSummary(ctx, gen.GetApiSummaryParams{Month: strPtr("2026-09")})
	require.NoError(t, err)

	lvlCat := gen.GetApiBreakdownParamsLevel("cat")
	cat, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-09-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvlCat,
	})
	require.NoError(t, err)
	lvlMerch := gen.GetApiBreakdownParamsLevel("merch")
	merch, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-09-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvlMerch,
	})
	require.NoError(t, err)

	assert.Equal(t, cat.TotalSpend, res.Current.SpendMinor, "summary spend must equal the Breakdown total")
	assert.Equal(t, cat.TransactionCount, res.Current.TransactionCount)

	require.LessOrEqual(t, len(res.TopCategories), 5)
	require.LessOrEqual(t, len(res.TopMerchants), 5)
	assert.Equal(t, cat.Groups[:len(res.TopCategories)], res.TopCategories)
	assert.Equal(t, merch.Groups[:len(res.TopMerchants)], res.TopMerchants)
}

func TestReport_Summary_IncomeSavedAndNet(t *testing.T) {
	_, svc := setupReportTestRig(t)

	res, err := svc.GetSummary(context.Background(), gen.GetApiSummaryParams{Month: strPtr("2026-09")})
	require.NoError(t, err)

	// testdata/blu_sept_2026.csv moves Rp3.000.000 into bluSaving on 3 Sep.
	assert.Equal(t, int64(300000000), res.Current.SavedMinor)
	assert.Positive(t, res.Current.IncomeMinor)

	for _, m := range append(res.Trend, res.Previous) {
		assert.Equal(t, m.IncomeMinor-m.SpendMinor, m.NetMinor, "net must be income minus spend for %s", m.Month)
	}

	// Months without statements are present in the trend with zero totals.
	assert.Equal(t, gen.SummaryMonth{Month: "2026-08"}, res.Previous)
}

// Income sources split the period's income by sender, so they never exceed it and their
// shares add up to 100% when there are five senders or fewer.
func TestReport_Summary_IncomeSources(t *testing.T) {
	_, svc := setupReportTestRig(t)

	res, err := svc.GetSummary(context.Background(), gen.GetApiSummaryParams{Month: strPtr("2026-09")})
	require.NoError(t, err)

	require.NotEmpty(t, res.IncomeSources)
	assert.LessOrEqual(t, len(res.IncomeSources), 5)
	var sum int64
	var shares float64
	for i, src := range res.IncomeSources {
		assert.NotEmpty(t, src.Key)
		assert.Positive(t, src.TransactionCount)
		if i > 0 {
			assert.LessOrEqual(t, src.AmountMinor, res.IncomeSources[i-1].AmountMinor, "sorted biggest first")
		}
		sum += src.AmountMinor
		shares += src.SharePercentage
	}
	assert.LessOrEqual(t, sum, res.Current.IncomeMinor)
	if len(res.IncomeSources) < 5 {
		assert.Equal(t, res.Current.IncomeMinor, sum)
		assert.InDelta(t, 100, shares, 0.01)
	}

	// The same holds for the year view.
	year, err := svc.GetSummary(context.Background(), yearParams("2026"))
	require.NoError(t, err)
	require.NotEmpty(t, year.IncomeSources)
}

func TestReport_Summary_TrendWindow(t *testing.T) {
	_, svc := setupReportTestRig(t)

	tests := []struct {
		name       string
		month      string
		months     *int
		wantMonths []string
		wantPrev   string
	}{
		{
			name:       "default six months",
			month:      "2026-09",
			wantMonths: []string{"2026-04", "2026-05", "2026-06", "2026-07", "2026-08", "2026-09"},
			wantPrev:   "2026-08",
		},
		{
			name:       "single month still reports previous",
			month:      "2026-09",
			months:     intPtr(1),
			wantMonths: []string{"2026-09"},
			wantPrev:   "2026-08",
		},
		{
			name:       "crosses a year boundary",
			month:      "2026-02",
			months:     intPtr(3),
			wantMonths: []string{"2025-12", "2026-01", "2026-02"},
			wantPrev:   "2026-01",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			res, err := svc.GetSummary(context.Background(), gen.GetApiSummaryParams{Month: strPtr(tc.month), Months: tc.months})
			require.NoError(t, err)

			var got []string
			for _, m := range res.Trend {
				got = append(got, m.Month)
			}
			assert.Equal(t, tc.wantMonths, got)
			assert.Equal(t, tc.month, res.Current.Month)
			assert.Equal(t, tc.wantPrev, res.Previous.Month)
		})
	}
}

func TestReport_Summary_InvalidParams(t *testing.T) {
	_, svc := setupReportTestRig(t)

	tests := []struct {
		name   string
		params gen.GetApiSummaryParams
	}{
		{"months zero", gen.GetApiSummaryParams{Months: intPtr(0)}},
		{"months too many", gen.GetApiSummaryParams{Months: intPtr(25)}},
		{"month out of range", gen.GetApiSummaryParams{Month: strPtr("2026-13")}},
		{"month wrong format", gen.GetApiSummaryParams{Month: strPtr("Sept 2026")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := svc.GetSummary(context.Background(), tc.params)
			assert.Error(t, err)
		})
	}
}

func TestReport_Summary_EmptyDatabase(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "empty.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	res, err := report.NewService(st).GetSummary(context.Background(), gen.GetApiSummaryParams{})
	require.NoError(t, err)

	assert.False(t, res.HasData)
	assert.Nil(t, res.FirstMonth)
	assert.Nil(t, res.LatestMonth)
	assert.Len(t, res.Trend, 6)
	assert.Zero(t, res.Current.SpendMinor)
	assert.Empty(t, res.TopCategories)
	assert.Empty(t, res.TopMerchants)
}
