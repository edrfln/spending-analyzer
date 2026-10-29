package enrich

import (
	"strings"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// DetectCashbackOrInterest identifies if a transaction is cashback, bank interest, or interest tax.
func DetectCashbackOrInterest(txn sqlc.Transaction) (matched bool, kind string) {
	descUpper := strings.ToUpper(strings.TrimSpace(txn.RawDescription))
	txnTypeUpper := strings.ToUpper(strings.TrimSpace(txn.TxnType))

	// Tax on interest: "Pajak Bunga"
	if strings.Contains(descUpper, "PAJAK BUNGA") {
		return true, "tax"
	}

	// Cashback
	if strings.Contains(descUpper, "CASHBACK") || strings.Contains(txnTypeUpper, "CASHBACK") {
		return true, "cashback"
	}

	// Bank interest: "Bunga" (e.g. "Bunga | BCA Digital", "Bunga Kantong", "Bunga Tabungan Bulanan")
	if strings.HasPrefix(descUpper, "BUNGA") || strings.Contains(descUpper, "| BUNGA") || strings.Contains(descUpper, "BUNGA KANTONG") || strings.Contains(descUpper, "BUNGA TABUNGAN") {
		return true, "interest"
	}

	return false, ""
}

