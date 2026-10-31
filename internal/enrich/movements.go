package enrich

import (
	"strings"

	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// ownMoneyMovementKind classifies rows that move the user's own money or return it,
// which would otherwise count as spending (debits) or income (credits). It returns ""
// for anything else.
func ownMoneyMovementKind(txn sqlc.Transaction) string {
	desc := strings.ToUpper(strings.TrimSpace(txn.RawDescription))
	cp := strings.ToUpper(txn.CounterpartyName)

	switch {
	// Jago pockets ("Kantong") are sub-accounts of one Jago account: "Tambah Uang Kantong"
	// moves money into a pocket, "Tarik Uang Kantong" takes it back out.
	case strings.HasPrefix(desc, "TAMBAH UANG KANTONG"),
		strings.HasPrefix(desc, "TARIK UANG KANTONG"),
		strings.Contains(cp, "PINDAH UANG ANTAR KANTONG"):
		return "internal_transfer"

	// Depositing cash, or withdrawing an e-wallet balance to the bank.
	case strings.HasPrefix(desc, "SETORAN TUNAI"),
		strings.HasPrefix(desc, "PENCAIRAN DANA DARI GOPA"):
		return "untracked_transfer"

	// Card refunds and released card holds ("PSD02-R" on Jago).
	case txn.AmountMinor > 0 && (strings.HasPrefix(desc, "PSD02-R") || strings.HasPrefix(desc, "REFUND")):
		return "refund"
	}
	return ""
}
