package enrich

import (
	"crypto/sha256"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// MatchedPair represents a matched pair of outgoing and incoming internal transfers.
type MatchedPair struct {
	Outgoing       sqlc.Transaction
	Incoming       sqlc.Transaction
	TransferPairID string
	TimeDelta      time.Duration
}

// MatchTransferPairs matches outgoing self-transfers with incoming rows across tracked accounts.
// Invariant: Same absolute amount, 0–2 days apart (0 <= delta <= 48h, or |delta| <= 48h), closest unpaired wins.
func MatchTransferPairs(
	outgoingList []sqlc.Transaction,
	incomingList []sqlc.Transaction,
	outInfoMap map[int64]SelfTransferInfo,
	inInfoMap map[int64]SelfTransferInfo,
	accountMap map[int64]sqlc.Account,
) ([]MatchedPair, map[int64]string) {
	// Candidate pair struct
	type candidatePair struct {
		outTx     sqlc.Transaction
		inTx      sqlc.Transaction
		timeDelta time.Duration
	}

	var candidates []candidatePair

	for _, outTx := range outgoingList {
		outAcc, outAccExists := accountMap[outTx.AccountID]
		if !outAccExists || outAcc.Tracked == 0 {
			continue // only tracked accounts can pair
		}

		outTime := parseTime(outTx.PostedAt)
		outAmt := int64(math.Abs(float64(outTx.AmountMinor)))
		outInfo := outInfoMap[outTx.ID]

		for _, inTx := range incomingList {
			inAcc, inAccExists := accountMap[inTx.AccountID]
			if !inAccExists || inAcc.Tracked == 0 {
				continue // only tracked accounts can pair
			}

			// Cannot pair with the exact same account
			if outTx.AccountID == inTx.AccountID {
				continue
			}

			// Must have identical absolute amount
			if inTx.AmountMinor != outAmt {
				continue
			}

			inTime := parseTime(inTx.PostedAt)
			delta := inTime.Sub(outTime)
			// Must be 0 to 2 days apart: incoming is between 0 hours and 48 hours after outgoing,
			// or within 48 hours in case of minor timestamp shifts
			absDelta := delta
			if absDelta < 0 {
				absDelta = -absDelta
			}
			if absDelta > 48*time.Hour {
				continue
			}

			// Provider compatibility check:
			// If outInfo specifically targeted a provider (e.g. seabank, jago, gopay),
			// verify inAcc matches that provider.
			if outInfo.TargetProvider != "" {
				if !strings.EqualFold(inAcc.Provider, outInfo.TargetProvider) {
					continue
				}
			}

			inInfo := inInfoMap[inTx.ID]
			if inInfo.TargetProvider != "" {
				if !strings.EqualFold(outAcc.Provider, inInfo.TargetProvider) {
					continue
				}
			}

			candidates = append(candidates, candidatePair{
				outTx:     outTx,
				inTx:      inTx,
				timeDelta: absDelta,
			})
		}
	}

	// Closest unpaired wins: sort candidates by timeDelta ascending, then by outTx.ID, inTx.ID
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].timeDelta != candidates[j].timeDelta {
			return candidates[i].timeDelta < candidates[j].timeDelta
		}
		if candidates[i].outTx.ID != candidates[j].outTx.ID {
			return candidates[i].outTx.ID < candidates[j].outTx.ID
		}
		return candidates[i].inTx.ID < candidates[j].inTx.ID
	})

	usedOut := make(map[int64]bool)
	usedIn := make(map[int64]bool)
	var matchedPairs []MatchedPair
	pairIDMap := make(map[int64]string)

	for _, cand := range candidates {
		if usedOut[cand.outTx.ID] || usedIn[cand.inTx.ID] {
			continue
		}

		usedOut[cand.outTx.ID] = true
		usedIn[cand.inTx.ID] = true

		// Generate deterministic transfer_pair_id
		pairID := generatePairID(cand.outTx, cand.inTx)

		pair := MatchedPair{
			Outgoing:       cand.outTx,
			Incoming:       cand.inTx,
			TransferPairID: pairID,
			TimeDelta:      cand.timeDelta,
		}
		matchedPairs = append(matchedPairs, pair)
		pairIDMap[cand.outTx.ID] = pairID
		pairIDMap[cand.inTx.ID] = pairID
	}

	return matchedPairs, pairIDMap
}

func generatePairID(outTx, inTx sqlc.Transaction) string {
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "pair:%d:%s:%d:%s", outTx.ID, outTx.RowHash, inTx.ID, inTx.RowHash)
	return fmt.Sprintf("pair_%x", h.Sum(nil)[:16])
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	formats := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05",
		"2006-01-02",
	}
	for _, f := range formats {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

