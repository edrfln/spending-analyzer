package report_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/enrich"
	"github.com/edrfln/spending-analyzer/internal/httpapi/gen"
	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/edrfln/spending-analyzer/internal/report"
	"github.com/edrfln/spending-analyzer/internal/store"
)

func findProjectRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod in ancestors")
		}
		dir = parent
	}
}

func setupReportTestRig(t *testing.T) (*store.Store, *report.Service) {
	t.Helper()
	root := findProjectRoot(t)

	dbPath := filepath.Join(t.TempDir(), "report_test.db")
	st, err := store.Open(dbPath)
	require.NoError(t, err)
	t.Cleanup(func() { _ = st.Close() })

	uploadsDir := t.TempDir()
	parsersDir := filepath.Join(root, "parsers")

	ingestSvc := ingest.NewService(st,
		ingest.WithUploadsDir(uploadsDir),
		ingest.WithParsersDir(parsersDir),
	)

	// Ingest Blu statement
	bluPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
	bluData, err := os.ReadFile(bluPath)
	require.NoError(t, err)
	_, err = ingestSvc.ImportBytes(context.Background(), 1, "blu_sept_2026.csv", bluData)
	require.NoError(t, err)

	// Ingest SeaBank statement
	seabankPath := filepath.Join(root, "parsers", "tests", "golden", "seabank_sample.pdf")
	seabankData, err := os.ReadFile(seabankPath)
	require.NoError(t, err)
	_, err = ingestSvc.ImportBytes(context.Background(), 0, "seabank_sample.pdf", seabankData)
	require.NoError(t, err)

	// Run enrichment pipeline
	cat := categorize.NewCategorizer(st)
	pipeline := enrich.NewPipeline(st, cat, []string{"JOHN DOE", "JANE DOE"})
	require.NoError(t, pipeline.RecomputeAll(context.Background()))

	svc := report.NewService(st)
	return st, svc
}

func parseDate(s string) openapi_types.Date {
	t, _ := time.Parse("2006-01-02", s)
	return openapi_types.Date{Time: t}
}

func TestReport_Breakdown_CategoryLevel_And_Sum100(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	lvlCat := gen.GetApiBreakdownParamsLevel("cat")
	res, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-09-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvlCat,
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	for _, g := range res.Groups {
		t.Logf("Group: key=%s cat=%s amt=%d share=%.2f%% count=%d", g.Key, g.CategoryName, g.AmountMinor, g.SharePercentage, g.TransactionCount)
	}

	// Verification Criterion: Shares sum to 100% ± 0.1%
	var shareSum float64
	var groupAmountSum int64
	for _, g := range res.Groups {
		shareSum += g.SharePercentage
		groupAmountSum += g.AmountMinor
		assert.NotEmpty(t, g.CategoryName)
		assert.NotEmpty(t, g.CategoryColor)
	}

	assert.InDelta(t, 100.0, shareSum, 0.1, "shares must sum to 100%% ± 0.1%%")
	assert.Equal(t, res.TotalSpend, groupAmountSum, "sum of groups amount must equal total spend")
}

func TestReport_Breakdown_DrillDown_TotalsMatchExactly(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	// 1. Get Category level breakdown
	lvlCat := gen.GetApiBreakdownParamsLevel("cat")
	catRes, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-09-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvlCat,
	})
	require.NoError(t, err)

	// Find "Food" category
	var foodGroup *gen.BreakdownGroup
	for _, g := range catRes.Groups {
		if g.Key == "Food" {
			foodGroup = &g
			break
		}
	}
	require.NotNil(t, foodGroup, "expected Food category group")

	// 2. Drill down into Food: path="cat:Food" (level defaults to plat)
	foodPath := "cat:Food"
	platRes, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From: parseDate("2026-09-01"),
		To:   parseDate("2026-09-30"),
		Path: &foodPath,
	})
	require.NoError(t, err)

	// Verification Criterion: Drill totals equal the parent row total exactly
	assert.Equal(t, foodGroup.AmountMinor, platRes.TotalSpend,
		"drill totals (%d) must equal the parent row total exactly (%d)", platRes.TotalSpend, foodGroup.AmountMinor)

	var platSum int64
	for _, g := range platRes.Groups {
		platSum += g.AmountMinor
	}
	assert.Equal(t, foodGroup.AmountMinor, platSum)

	// In Blu Sept data, Food transactions are QRIS in-store ("Direct, no platform")
	var directGroup *gen.BreakdownGroup
	for _, g := range platRes.Groups {
		if g.Key == "Direct, no platform" {
			directGroup = &g
			break
		}
	}
	require.NotNil(t, directGroup, "expected Direct, no platform group in Food")

	// 3. Drill down into Food > Direct: path="cat:Food,plat:Direct, no platform" (level defaults to merch)
	merchPath := "cat:Food,plat:Direct, no platform"
	merchRes, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From: parseDate("2026-09-01"),
		To:   parseDate("2026-09-30"),
		Path: &merchPath,
	})
	require.NoError(t, err)

	assert.Equal(t, directGroup.AmountMinor, merchRes.TotalSpend,
		"merchant drill totals (%d) must equal the parent Direct, no platform total exactly (%d)", merchRes.TotalSpend, directGroup.AmountMinor)

	var merchSum int64
	for _, g := range merchRes.Groups {
		merchSum += g.AmountMinor
	}
	assert.Equal(t, directGroup.AmountMinor, merchSum)

	// 4. Also drill down into PayLater (platform Shopee, merchant SpayLater)
	var payLaterGroup *gen.BreakdownGroup
	for _, g := range catRes.Groups {
		if g.Key == "PayLater" {
			payLaterGroup = &g
			break
		}
	}
	require.NotNil(t, payLaterGroup)

	payLaterPath := "cat:PayLater"
	payLaterPlatRes, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From: parseDate("2026-09-01"),
		To:   parseDate("2026-09-30"),
		Path: &payLaterPath,
	})
	require.NoError(t, err)
	assert.Equal(t, payLaterGroup.AmountMinor, payLaterPlatRes.TotalSpend)

	var shopeeGroup *gen.BreakdownGroup
	for _, g := range payLaterPlatRes.Groups {
		if g.Key == "Shopee" {
			shopeeGroup = &g
			break
		}
	}
	require.NotNil(t, shopeeGroup)

	shopeePath := "cat:PayLater,plat:Shopee"
	shopeeMerchRes, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From: parseDate("2026-09-01"),
		To:   parseDate("2026-09-30"),
		Path: &shopeePath,
	})
	require.NoError(t, err)
	assert.Equal(t, shopeeGroup.AmountMinor, shopeeMerchRes.TotalSpend)
}

func TestReport_Breakdown_FeeFolding(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	// In Blu Sept data:
	// Pembelian Token PLN is -Rp200.000 (-20000000 cents)
	// Biaya Admin PLN is -Rp2.500 (-250000 cents) with shared ref
	// Folded PLN token spend should be exactly Rp202.500 (20250000 cents)
	merchPath := "cat:Bills & utilities"
	lvlMerch := gen.GetApiBreakdownParamsLevel("merch")
	res, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:  parseDate("2026-09-01"),
		To:    parseDate("2026-09-30"),
		Level: &lvlMerch,
		Path:  &merchPath,
	})
	require.NoError(t, err)

	var plnGroup *gen.BreakdownGroup
	for _, g := range res.Groups {
		if g.Key == "PLN" {
			plnGroup = &g
			break
		}
	}
	require.NotNil(t, plnGroup, "expected PLN merchant group")
	assert.Equal(t, int64(20250000), plnGroup.AmountMinor, "PLN spend must include folded admin fee (200.000 + 2.500 = 202.500)")
}

func TestReport_Breakdown_ComparePreviousPeriod(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	compareTrue := true
	res, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
		From:    parseDate("2026-09-01"),
		To:      parseDate("2026-09-30"),
		Compare: &compareTrue,
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	assert.NotNil(t, res.PreviousTotalSpend)
	// Since August has no statement data, previous total spend should be 0
	assert.Equal(t, int64(0), *res.PreviousTotalSpend)

	for _, g := range res.Groups {
		assert.NotNil(t, g.DeltaAmountMinor)
		assert.Equal(t, g.AmountMinor, *g.DeltaAmountMinor)
	}
}

func TestReport_NotCounted_Summary(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	res, err := svc.GetNotCounted(ctx, gen.GetApiNotCountedParams{
		From: parseDate("2026-09-01"),
		To:   parseDate("2026-09-30"),
	})
	require.NoError(t, err)
	require.NotNil(t, res)

	assert.Greater(t, res.TotalMinor, int64(700000000), "not counted should be > Rp7.0M (self-transfers to SeaBank, Jago, bluSaving)")
	assert.NotEmpty(t, res.Items)

	var sumItems int64
	kinds := make(map[string]bool)
	for _, it := range res.Items {
		t.Logf("Not Counted Item: title=%s kind=%s amt=%d count=%d", it.Title, it.Kind, it.AmountMinor, it.Count)
		sumItems += it.AmountMinor
		kinds[it.Kind] = true
		assert.NotEmpty(t, it.Title)
		assert.Greater(t, it.Count, 0)
	}
	assert.Equal(t, res.TotalMinor, sumItems)
	assert.True(t, kinds["internal_transfer"])
	assert.True(t, kinds["untracked_transfer"])
}

func TestReport_Performance_Under50ms(t *testing.T) {
	_, svc := setupReportTestRig(t)
	ctx := context.Background()

	// Verification Criterion: Query response time < 50 ms
	start := time.Now()
	for i := 0; i < 10; i++ {
		_, err := svc.GetBreakdown(ctx, gen.GetApiBreakdownParams{
			From: parseDate("2026-09-01"),
			To:   parseDate("2026-09-30"),
		})
		require.NoError(t, err)
	}
	elapsed := time.Since(start)
	avgDuration := elapsed / 10

	assert.Less(t, avgDuration, 50*time.Millisecond, "average query time must be < 50ms, took %v", avgDuration)
}
