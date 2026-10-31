package enrich

import (
	"sort"
	"time"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// hintWindow is how far apart a bank debit and the e-wallet payment that caused it may be
// posted. The two statements stamp the same payment within minutes; a day also absorbs a
// payment made just before midnight and settled after it.
const hintWindow = 24 * time.Hour

// MatchPaymentHints pairs each bank debit with the e-wallet payment that caused it, by equal
// amount and nearest time, one hint per debit. It returns the merchant for each matched
// transaction ID. Hints that name the same payment (overlapping e-wallet statements) count
// once. Debits in e-wallet accounts or already settled by hand are never matched.
func MatchPaymentHints(
	txns []sqlc.Transaction,
	hints []sqlc.PaymentHint,
	accounts map[int64]sqlc.Account,
	skip map[int64]bool,
) map[int64]string {
	type hintKey struct {
		ref, postedAt, merchant string
		amount                  int64
	}
	seen := make(map[hintKey]bool, len(hints))
	var unique []sqlc.PaymentHint
	for _, h := range hints {
		k := hintKey{ref: h.Ref, amount: h.AmountMinor}
		if h.Ref == "" {
			k.postedAt, k.merchant = h.PostedAt, h.Merchant
		}
		if !seen[k] {
			seen[k] = true
			unique = append(unique, h)
		}
	}

	type pair struct {
		txn  int64
		hint int
		gap  time.Duration
	}
	byAmount := make(map[int64][]int)
	for i, h := range unique {
		byAmount[h.AmountMinor] = append(byAmount[h.AmountMinor], i)
	}

	var pairs []pair
	for _, t := range txns {
		if t.AmountMinor >= 0 || skip[t.ID] || accounts[t.AccountID].Provider == "gopay" {
			continue
		}
		tt := parseTime(t.PostedAt)
		for _, i := range byAmount[t.AmountMinor] {
			gap := tt.Sub(parseTime(unique[i].PostedAt))
			if gap < 0 {
				gap = -gap
			}
			if gap <= hintWindow {
				pairs = append(pairs, pair{txn: t.ID, hint: i, gap: gap})
			}
		}
	}
	sort.SliceStable(pairs, func(a, b int) bool { return pairs[a].gap < pairs[b].gap })

	matched := make(map[int64]string)
	usedHint := make(map[int]bool)
	for _, p := range pairs {
		if _, done := matched[p.txn]; done || usedHint[p.hint] {
			continue
		}
		matched[p.txn] = unique[p.hint].Merchant
		usedHint[p.hint] = true
	}
	return matched
}
