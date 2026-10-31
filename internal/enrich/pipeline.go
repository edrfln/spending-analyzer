package enrich

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/edrfln/spending-analyzer/internal/categorize"
	"github.com/edrfln/spending-analyzer/internal/store"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// Pipeline manages the 8-step classification and enrichment pipeline.
type Pipeline struct {
	store       *store.Store
	categorizer *categorize.Categorizer
	ownerNames  []string
}

// NewPipeline creates a new Pipeline instance.
func NewPipeline(st *store.Store, cat *categorize.Categorizer, ownerNames []string) *Pipeline {
	if cat == nil {
		cat = categorize.NewCategorizer(st)
	}
	return &Pipeline{
		store:       st,
		categorizer: cat,
		ownerNames:  ownerNames,
	}
}

// RecomputeAll re-evaluates enrichment for all transactions in the database,
// preserving any manual overrides (is_manual == 1).
func (p *Pipeline) RecomputeAll(ctx context.Context) error {
	// 1. Fetch metadata (accounts, categories, platforms, merchants, rules)
	accounts, err := p.store.Queries().ListAccounts(ctx)
	if err != nil {
		return fmt.Errorf("listing accounts: %w", err)
	}
	accountMap := make(map[int64]sqlc.Account, len(accounts))
	var ownAccounts []sqlc.Account
	for _, a := range accounts {
		accountMap[a.ID] = a
		if a.IsOwn == 1 {
			ownAccounts = append(ownAccounts, a)
		}
	}

	categories, err := p.store.Queries().ListCategories(ctx)
	if err != nil {
		return fmt.Errorf("listing categories: %w", err)
	}
	catMapByName := make(map[string]int64, len(categories))
	for _, c := range categories {
		catMapByName[c.Name] = c.ID
	}

	platforms, err := p.store.Queries().ListPlatforms(ctx)
	if err != nil {
		return fmt.Errorf("listing platforms: %w", err)
	}
	platMapByName := make(map[string]int64, len(platforms))
	for _, pl := range platforms {
		platMapByName[pl.Name] = pl.ID
	}

	merchants, err := p.store.Queries().ListMerchants(ctx)
	if err != nil {
		return fmt.Errorf("listing merchants: %w", err)
	}
	merchMapByName := make(map[string]int64, len(merchants))
	for _, m := range merchants {
		merchMapByName[m.Name] = m.ID
	}

	rules, err := p.store.Queries().ListCategoryRules(ctx)
	if err != nil {
		return fmt.Errorf("listing rules: %w", err)
	}

	// 2. Fetch existing enrichments
	existingEnrichments, err := p.store.Queries().ListAllEnrichments(ctx)
	if err != nil {
		return fmt.Errorf("listing existing enrichments: %w", err)
	}
	manualEnrichments := make(map[int64]sqlc.Enrichment)
	for _, e := range existingEnrichments {
		if e.IsManual == 1 {
			manualEnrichments[e.TransactionID] = e
		}
	}

	// 3. Fetch all transactions in chronological order
	transactions, err := p.store.Queries().ListAllTransactions(ctx)
	if err != nil {
		return fmt.Errorf("listing transactions: %w", err)
	}
	if len(transactions) == 0 {
		return nil
	}

	// Merchants of bank-funded e-wallet payments, to categorise the bank's bare debit.
	paymentHints, err := p.store.Queries().ListPaymentHints(ctx)
	if err != nil {
		return fmt.Errorf("listing payment hints: %w", err)
	}
	hintMerchant := MatchPaymentHints(transactions, paymentHints, accountMap, nil)

	// 4. Step 1: Self-transfer detection for candidate matching
	outInfoMap := make(map[int64]SelfTransferInfo)
	inInfoMap := make(map[int64]SelfTransferInfo)
	var outgoingCandidates []sqlc.Transaction
	var incomingCandidates []sqlc.Transaction

	for _, txn := range transactions {
		if _, isManual := manualEnrichments[txn.ID]; isManual {
			continue // skip manual transactions from automatic matching
		}

		currentAcc := accountMap[txn.AccountID]
		info := DetectSelfTransfer(txn, currentAcc, p.ownerNames, ownAccounts)

		if info.IsSelfTransfer {
			if info.IsOutgoing {
				outInfoMap[txn.ID] = info
				outgoingCandidates = append(outgoingCandidates, txn)
			} else if info.IsIncoming {
				inInfoMap[txn.ID] = info
				incomingCandidates = append(incomingCandidates, txn)
			}
		} else if info.IsIncoming && currentAcc.Tracked == 1 {
			// Tracked incoming rows can potentially receive a transfer
			inInfoMap[txn.ID] = info
			incomingCandidates = append(incomingCandidates, txn)
		}
	}

	// Step 2: Match transfer pairs
	_, pairIDMap := MatchTransferPairs(outgoingCandidates, incomingCandidates, outInfoMap, inInfoMap, accountMap)

	// Step 3-8: Determine enrichment for each transaction
	type enrichmentPlan struct {
		txnID     int64
		kind      string
		catID     sql.NullInt64
		platID    sql.NullInt64
		merchID   sql.NullInt64
		parentID  sql.NullInt64
		pairID    sql.NullString
		ruleID    sql.NullInt64
		isOneOff  int64
		isManual  int64
	}

	var plans []enrichmentPlan

	for _, txn := range transactions {
		// If manual, preserve manual values
		if manual, ok := manualEnrichments[txn.ID]; ok {
			plans = append(plans, enrichmentPlan{
				txnID:    txn.ID,
				kind:     manual.Kind,
				catID:    manual.CategoryID,
				platID:   manual.PlatformID,
				merchID:  manual.MerchantID,
				parentID: manual.ParentTransactionID,
				pairID:   manual.TransferPairID,
				ruleID:   manual.RuleID,
				isOneOff: manual.IsOneOff,
				isManual: 1,
			})
			continue
		}

		var plan enrichmentPlan
		plan.txnID = txn.ID

		// Check if matched transfer pair
		if pairID, isMatched := pairIDMap[txn.ID]; isMatched {
			plan.kind = "internal_transfer"
			plan.pairID = sql.NullString{String: pairID, Valid: true}
			plans = append(plans, plan)
			continue
		}

		// Check self transfer info
		outInfo, isOutSelf := outInfoMap[txn.ID]
		inInfo, isInSelf := inInfoMap[txn.ID]

		// Savings (bluSaving)
		if (isOutSelf && outInfo.IsSavings) || (isInSelf && inInfo.IsSavings) {
			plan.kind = "internal_transfer"
			if savCatID, ok := catMapByName["Savings"]; ok {
				plan.catID = sql.NullInt64{Int64: savCatID, Valid: true}
			}
			plans = append(plans, plan)
			continue
		}

		// Unmatched self-transfer -> untracked_transfer
		if isOutSelf || (isInSelf && inInfo.IsSelfTransfer) {
			plan.kind = "untracked_transfer"
			plans = append(plans, plan)
			continue
		}

		// Fees (starts with "Biaya")
		if isFee, parentID := DetectFee(txn, transactions); isFee {
			plan.kind = "fee"
			if parentID > 0 {
				plan.parentID = sql.NullInt64{Int64: parentID, Valid: true}
			}
			plans = append(plans, plan)
			continue
		}

		// Cashback, Interest, Tax
		if isCashbackOrInterest, kind := DetectCashbackOrInterest(txn); isCashbackOrInterest {
			plan.kind = kind
			plans = append(plans, plan)
			continue
		}

		// Debt payment (SpayLater, Indodana)
		descUpper := strings.ToUpper(txn.RawDescription)
		if strings.Contains(descUpper, "SPAYLATER") {
			plan.kind = "spend"
			if payLaterCatID, ok := catMapByName["PayLater"]; ok {
				plan.catID = sql.NullInt64{Int64: payLaterCatID, Valid: true}
			}
			if shopeePlatID, ok := platMapByName["Shopee"]; ok {
				plan.platID = sql.NullInt64{Int64: shopeePlatID, Valid: true}
			}
			if spayLaterMerchID, ok := merchMapByName["SpayLater"]; ok {
				plan.merchID = sql.NullInt64{Int64: spayLaterMerchID, Valid: true}
			}
			plans = append(plans, plan)
			continue
		}
		if strings.Contains(descUpper, "INDODANA") {
			plan.kind = "spend"
			if payLaterCatID, ok := catMapByName["PayLater"]; ok {
				plan.catID = sql.NullInt64{Int64: payLaterCatID, Valid: true}
			}
			plans = append(plans, plan)
			continue
		}

		// Currency exchange (Beli/Jual Valas) only converts your own money between
		// currencies, so neither side is spending or income.
		if strings.Contains(descUpper, "VALAS") {
			plan.kind = "untracked_transfer"
			plans = append(plans, plan)
			continue
		}

		// Moves between pockets of the same Jago account, cash deposits and e-wallet
		// withdrawals only move the user's own money; card refunds give money back.
		// None of them is spending or income.
		if kind := ownMoneyMovementKind(txn); kind != "" {
			plan.kind = kind
			plans = append(plans, plan)
			continue
		}

		// Sign resolution: Remaining negatives -> spend; positives -> income
		if txn.AmountMinor > 0 {
			plan.kind = "income"
			plans = append(plans, plan)
			continue
		}

		// Negative amount -> spend
		plan.kind = "spend"

		// Rule-based categorization
		// A bank debit that only says "GoPay" is categorised by what the e-wallet statement
		// says it bought; a broad rule on the bank's own text must not win over that.
		var matchRes categorize.MatchResult
		merchant := hintMerchant[txn.ID]
		if merchant != "" {
			matchRes = p.categorizer.Match(ctx, merchant, "", rules, catMapByName, platMapByName)
		}
		if merchant == "" || !matchRes.RuleID.Valid {
			desc := txn.RawDescription
			if merchant != "" {
				desc += " " + merchant
			}
			matchRes = p.categorizer.Match(ctx, desc, txn.CounterpartyName, rules, catMapByName, platMapByName)
		}
		if matchRes.KindOverride != "" {
			plan.kind = matchRes.KindOverride
		}
		plan.catID = matchRes.CategoryID
		plan.platID = matchRes.PlatformID
		plan.merchID = matchRes.MerchantID
		plan.ruleID = matchRes.RuleID

		plans = append(plans, plan)
	}

	// 5. Transactionally upsert all enrichments
	return p.store.WithTx(ctx, func(q *sqlc.Queries) error {
		if err := q.ClearTransactionHints(ctx); err != nil {
			return fmt.Errorf("clearing transaction hints: %w", err)
		}
		for txnID, merchant := range hintMerchant {
			if err := q.SetTransactionHint(ctx, sqlc.SetTransactionHintParams{TransactionID: txnID, Merchant: merchant}); err != nil {
				return fmt.Errorf("saving hint for txn %d: %w", txnID, err)
			}
		}
		for _, pl := range plans {
			_, err := q.UpsertEnrichment(ctx, sqlc.UpsertEnrichmentParams{
				TransactionID:       pl.txnID,
				Kind:                pl.kind,
				CategoryID:          pl.catID,
				PlatformID:          pl.platID,
				MerchantID:          pl.merchID,
				ParentTransactionID: pl.parentID,
				TransferPairID:      pl.pairID,
				RuleID:              pl.ruleID,
				IsOneOff:            pl.isOneOff,
				IsManual:            pl.isManual,
			})
			if err != nil {
				return fmt.Errorf("upserting enrichment for txn %d: %w", pl.txnID, err)
			}
		}
		return nil
	})
}

