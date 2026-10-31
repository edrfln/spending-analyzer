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

func yearParams(year string) gen.GetApiSummaryParams {
	p := gen.GetApiSummaryParamsPeriodYear
	params := gen.GetApiSummaryParams{Period: &p}
	if year != "" {
		params.Year = &year
	}
	return params
}

// The latest year stops at the latest imported month and is compared like-for-like.
func TestReport_SummaryYear_DefaultsToLatestYearThroughLatestMonth(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	res, err := svc.GetSummary(ctx, yearParams(""))
	require.NoError(t, err)

	assert.Equal(t, gen.SummaryResponsePeriodYear, res.Period)
	assert.Equal(t, "2026", res.Month)
	require.NotNil(t, res.ThroughMonth)
	assert.Equal(t, "2026-09", *res.ThroughMonth, "fixtures end in September")
	assert.Equal(t, "2026", res.Current.Month)
	assert.Equal(t, "2025", res.Previous.Month)

	require.Len(t, res.Trend, 9, "January through September")
	assert.Equal(t, "2026-01", res.Trend[0].Month)
	assert.Equal(t, "2026-09", res.Trend[8].Month)

	// Year spend equals the Breakdown over the same range, and the sum of its months.
	lvl := gen.GetApiBreakdownParamsLevel("cat")
	bd, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-01-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvl,
	})
	require.NoError(t, err)
	assert.Equal(t, bd.TotalSpend, res.Current.SpendMinor)
	assert.Equal(t, bd.TransactionCount, res.Current.TransactionCount)

	var sumSpend, sumIncome, sumSaved int64
	for _, m := range res.Trend {
		sumSpend += m.SpendMinor
		sumIncome += m.IncomeMinor
		sumSaved += m.SavedMinor
	}
	assert.Equal(t, sumSpend, res.Current.SpendMinor)
	assert.Equal(t, sumIncome, res.Current.IncomeMinor)
	assert.Equal(t, sumSaved, res.Current.SavedMinor)
	assert.Equal(t, res.Current.IncomeMinor-res.Current.SpendMinor, res.Current.NetMinor)

	require.NotNil(t, res.AverageMonthlySpendMinor)
	assert.Equal(t, res.Current.SpendMinor/9, *res.AverageMonthlySpendMinor)

	require.NotEmpty(t, res.TopCategories)
	assert.Equal(t, bd.Groups[0].Key, res.TopCategories[0].Key)
	assert.LessOrEqual(t, len(res.TopMerchants), 5)

	// Nothing was imported for 2025, so the comparison is empty rather than a full year.
	assert.Zero(t, res.Previous.SpendMinor)
}

// A finished year covers all twelve months.
func TestReport_SummaryYear_PastYearCoversTwelveMonths(t *testing.T) {
	_, svc := setupReportTestRig(t)

	res, err := svc.GetSummary(context.Background(), yearParams("2025"))
	require.NoError(t, err)

	assert.Equal(t, "2025", res.Month)
	require.NotNil(t, res.ThroughMonth)
	assert.Equal(t, "2025-12", *res.ThroughMonth)
	assert.Len(t, res.Trend, 12)
	assert.Zero(t, res.Current.SpendMinor)
	assert.Equal(t, "2024", res.Previous.Month)
}

func TestReport_SummaryYear_InvalidYear(t *testing.T) {
	_, svc := setupReportTestRig(t)

	for _, y := range []string{"26", "2026-09", "abcd"} {
		_, err := svc.GetSummary(context.Background(), yearParams(y))
		assert.Error(t, err, "year %q", y)
	}
}

func TestReport_SummaryYear_EmptyDatabase(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "empty.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	res, err := report.NewService(st).GetSummary(context.Background(), yearParams(""))
	require.NoError(t, err)

	assert.False(t, res.HasData)
	assert.Len(t, res.Trend, 12)
	assert.Zero(t, res.Current.SpendMinor)
}
