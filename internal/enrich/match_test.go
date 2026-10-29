package enrich

import (
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

func TestMatchTransferPairs(t *testing.T) {
	accBlu := sqlc.Account{ID: 1, Provider: "blu", Name: "Blu", Tracked: 1, IsOwn: 1}
	accSeaBank := sqlc.Account{ID: 2, Provider: "seabank", Name: "SeaBank", Tracked: 1, IsOwn: 1}
	accSaqu := sqlc.Account{ID: 3, Provider: "saqu", Name: "Saqu", Tracked: 0, IsOwn: 1} // untracked

	accountMap := map[int64]sqlc.Account{
		1: accBlu,
		2: accSeaBank,
		3: accSaqu,
	}

	t.Run("Blu and SeaBank 1 Sep exact match", func(t *testing.T) {
		outTx := sqlc.Transaction{
			ID:             101,
			AccountID:      1,
			PostedAt:       "2026-09-01T10:00:00+07:00",
			AmountMinor:    -200000000, // Rp2.000.000
			RawDescription: "Transfer ke JANE DOE | SEABANK | 1788247493001419",
			RowHash:        "hash_out_1",
		}
		inTx := sqlc.Transaction{
			ID:             201,
			AccountID:      2,
			PostedAt:       "2026-09-01T10:05:00+07:00",
			AmountMinor:    200000000,
			RawDescription: "Transfer Masuk | BCA Digital 001122334455",
			RowHash:        "hash_in_1",
		}

		outInfoMap := map[int64]SelfTransferInfo{
			101: {IsSelfTransfer: true, TargetProvider: "seabank", TargetAccountID: 2, IsOutgoing: true},
		}
		inInfoMap := map[int64]SelfTransferInfo{
			201: {IsSelfTransfer: true, TargetProvider: "blu", TargetAccountID: 1, IsIncoming: true},
		}

		pairs, pairIDMap := MatchTransferPairs([]sqlc.Transaction{outTx}, []sqlc.Transaction{inTx}, outInfoMap, inInfoMap, accountMap)
		if len(pairs) != 1 {
			t.Fatalf("expected 1 matched pair, got %d", len(pairs))
		}
		if pairs[0].Outgoing.ID != 101 || pairs[0].Incoming.ID != 201 {
			t.Fatalf("unexpected pair IDs: out=%d in=%d", pairs[0].Outgoing.ID, pairs[0].Incoming.ID)
		}
		if pairIDMap[101] == "" || pairIDMap[101] != pairIDMap[201] {
			t.Fatalf("expected matching transfer_pair_id for both sides, got out=%s in=%s", pairIDMap[101], pairIDMap[201])
		}
	})

	t.Run("Match within 2 days (48 hours)", func(t *testing.T) {
		outTx := sqlc.Transaction{
			ID:          102,
			AccountID:   1,
			PostedAt:    "2026-09-01T10:00:00+07:00",
			AmountMinor: -50000000,
			RowHash:     "hash_out_2",
		}
		inTx := sqlc.Transaction{
			ID:          202,
			AccountID:   2,
			PostedAt:    "2026-09-02T15:00:00+07:00", // +29 hours
			AmountMinor: 50000000,
			RowHash:     "hash_in_2",
		}

		outInfoMap := map[int64]SelfTransferInfo{102: {IsSelfTransfer: true, TargetProvider: "seabank"}}
		inInfoMap := map[int64]SelfTransferInfo{202: {IsSelfTransfer: true, TargetProvider: "blu"}}

		pairs, _ := MatchTransferPairs([]sqlc.Transaction{outTx}, []sqlc.Transaction{inTx}, outInfoMap, inInfoMap, accountMap)
		if len(pairs) != 1 {
			t.Fatalf("expected match within 48h, got %d pairs", len(pairs))
		}
	})

	t.Run("Reject match beyond 2 days (48 hours)", func(t *testing.T) {
		outTx := sqlc.Transaction{
			ID:          103,
			AccountID:   1,
			PostedAt:    "2026-09-01T10:00:00+07:00",
			AmountMinor: -50000000,
			RowHash:     "hash_out_3",
		}
		inTx := sqlc.Transaction{
			ID:          203,
			AccountID:   2,
			PostedAt:    "2026-09-04T12:00:00+07:00", // +74 hours (beyond 48 hours)
			AmountMinor: 50000000,
			RowHash:     "hash_in_3",
		}

		outInfoMap := map[int64]SelfTransferInfo{103: {IsSelfTransfer: true, TargetProvider: "seabank"}}
		inInfoMap := map[int64]SelfTransferInfo{203: {IsSelfTransfer: true, TargetProvider: "blu"}}

		pairs, _ := MatchTransferPairs([]sqlc.Transaction{outTx}, []sqlc.Transaction{inTx}, outInfoMap, inInfoMap, accountMap)
		if len(pairs) != 0 {
			t.Fatalf("expected 0 pairs for > 48h, got %d", len(pairs))
		}
	})

	t.Run("Reject match with untracked account (Saqu)", func(t *testing.T) {
		outTx := sqlc.Transaction{
			ID:          104,
			AccountID:   1, // Blu (tracked)
			PostedAt:    "2026-09-01T10:00:00+07:00",
			AmountMinor: -50000000,
			RowHash:     "hash_out_4",
		}
		inTx := sqlc.Transaction{
			ID:          301,
			AccountID:   3, // Saqu (untracked)
			PostedAt:    "2026-09-01T10:05:00+07:00",
			AmountMinor: 50000000,
			RowHash:     "hash_in_saqu",
		}

		outInfoMap := map[int64]SelfTransferInfo{104: {IsSelfTransfer: true, TargetProvider: "saqu"}}
		inInfoMap := map[int64]SelfTransferInfo{301: {IsSelfTransfer: true, TargetProvider: "blu"}}

		pairs, _ := MatchTransferPairs([]sqlc.Transaction{outTx}, []sqlc.Transaction{inTx}, outInfoMap, inInfoMap, accountMap)
		if len(pairs) != 0 {
			t.Fatalf("expected 0 pairs when target account is untracked, got %d", len(pairs))
		}
	})

	t.Run("Closest unpaired wins (greedy minimum delta)", func(t *testing.T) {
		t0, _ := time.Parse(time.RFC3339, "2026-09-01T10:00:00Z")

		out1 := sqlc.Transaction{ID: 1, AccountID: 1, PostedAt: t0.Format(time.RFC3339), AmountMinor: -100000, RowHash: "o1"}
		out2 := sqlc.Transaction{ID: 2, AccountID: 1, PostedAt: t0.Add(24 * time.Hour).Format(time.RFC3339), AmountMinor: -100000, RowHash: "o2"}

		in1 := sqlc.Transaction{ID: 10, AccountID: 2, PostedAt: t0.Add(2 * time.Hour).Format(time.RFC3339), AmountMinor: 100000, RowHash: "i1"}

		outInfoMap := map[int64]SelfTransferInfo{
			1: {IsSelfTransfer: true, TargetProvider: "seabank"},
			2: {IsSelfTransfer: true, TargetProvider: "seabank"},
		}
		inInfoMap := map[int64]SelfTransferInfo{
			10: {IsSelfTransfer: true, TargetProvider: "blu"},
		}

		pairs, _ := MatchTransferPairs([]sqlc.Transaction{out1, out2}, []sqlc.Transaction{in1}, outInfoMap, inInfoMap, accountMap)
		if len(pairs) != 1 {
			t.Fatalf("expected 1 pair, got %d", len(pairs))
		}
		// in1 is 2h away from out1, but 22h away from out2. out1 should win!
		if pairs[0].Outgoing.ID != 1 {
			t.Fatalf("expected out1 (closest) to win, got out ID %d", pairs[0].Outgoing.ID)
		}
	})
}

