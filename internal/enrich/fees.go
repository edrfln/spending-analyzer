package enrich

import (
	"strings"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// DetectFee checks if a transaction is a fee and finds its parent transaction by shared reference.
func DetectFee(txn sqlc.Transaction, allTxns []sqlc.Transaction) (isFee bool, parentID int64) {
	descUpper := strings.ToUpper(strings.TrimSpace(txn.RawDescription))
	if !strings.HasPrefix(descUpper, "BIAYA") {
		return false, 0
	}

	isFee = true
	ref := strings.TrimSpace(txn.Ref)
	if ref == "" {
		return true, 0
	}

	// Find the transaction sharing the same ref (which is not a fee itself)
	for _, candidate := range allTxns {
		if candidate.ID == txn.ID {
			continue
		}
		if candidate.Ref != "" && strings.EqualFold(candidate.Ref, ref) {
			candDesc := strings.ToUpper(strings.TrimSpace(candidate.RawDescription))
			if !strings.HasPrefix(candDesc, "BIAYA") {
				return true, candidate.ID
			}
		}
	}

	return true, 0
}

