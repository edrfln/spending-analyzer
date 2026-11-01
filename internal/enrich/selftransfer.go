package enrich

import (
	"strings"

	"github.com/edrfln/spending-analyzer/internal/domain"
	"github.com/edrfln/spending-analyzer/internal/store/sqlc"
)

// SelfTransferInfo holds the result of self-transfer detection.
type SelfTransferInfo struct {
	IsSelfTransfer   bool
	TargetProvider   string // e.g. "seabank", "jago", "gopay", "saqu", "bca", "blu"
	TargetAccountID  int64
	IsOutgoing       bool
	IsIncoming       bool
	IsSavings        bool
}

// DetectSelfTransfer identifies whether a transaction represents money moving between own accounts.
func DetectSelfTransfer(
	txn sqlc.Transaction,
	currentAccount sqlc.Account,
	ownerNames []string,
	ownAccounts []sqlc.Account,
) SelfTransferInfo {
	descUpper := strings.ToUpper(txn.RawDescription)
	cpNameUpper := strings.ToUpper(strings.TrimSpace(txn.CounterpartyName))
	cpBankUpper := strings.ToUpper(strings.TrimSpace(txn.CounterpartyBank))
	cpAccountNo := domain.NormalizeAccountNo(txn.CounterpartyAccount)

	info := SelfTransferInfo{
		IsOutgoing: txn.AmountMinor < 0,
		IsIncoming: txn.AmountMinor > 0,
	}

	// 1. Savings check (bluSaving, and placing/withdrawing a bluDeposit time deposit;
	// deposit interest "Bunga | bluDeposit" is left to interest detection)
	if strings.Contains(descUpper, "BLUSAVING") ||
		strings.Contains(descUpper, "PENEMPATAN BLUDEPOSIT") || strings.Contains(descUpper, "PENCAIRAN BLUDEPOSIT") {
		info.IsSelfTransfer = true
		info.IsSavings = true
		info.TargetProvider = "blusaving"
		return info
	}

	// 2. GoPay top-up check (e-wallet top-up to own e-wallet)
	if strings.Contains(descUpper, "TOP UP E-WALLET") && strings.Contains(descUpper, "GOPAY") {
		info.IsSelfTransfer = true
		info.TargetProvider = "gopay"
		for _, acc := range ownAccounts {
			if strings.EqualFold(acc.Provider, "gopay") {
				info.TargetAccountID = acc.ID
				break
			}
		}
		return info
	}

	// 3. Counterparty Name matches OWNER_NAMES
	matchesOwner := false
	for _, owner := range ownerNames {
		ownerUpper := strings.ToUpper(strings.TrimSpace(owner))
		if ownerUpper == "" {
			continue
		}
		if cpNameUpper == ownerUpper || strings.Contains(cpNameUpper, ownerUpper) || strings.Contains(descUpper, ownerUpper) ||
			isCutOffName(cpNameUpper, ownerUpper) {
			matchesOwner = true
			break
		}
	}

	// 4. Counterparty account number matches any own account (digits only, so
	// formatting differences between banks don't matter)
	matchesOwnAccountNo := false
	if cpAccountNo != "" {
		for _, acc := range ownAccounts {
			if own := domain.NormalizeAccountNo(acc.AccountNo); own != "" && own == cpAccountNo {
				matchesOwnAccountNo = true
				info.TargetAccountID = acc.ID
				info.TargetProvider = acc.Provider
				break
			}
		}
	}

	// Identify target provider/account if counterparty bank or description indicates an own provider
	targetProvider := ""
	var targetAccountID int64
	// Blu is "BCA Digital" / "PT. Bank Digital BCA" to other banks; without this the
	// generic "BCA" match below would pick the separate BCA account.
	if strings.Contains(cpBankUpper, "BCA") && strings.Contains(cpBankUpper, "DIGITAL") {
		for _, acc := range ownAccounts {
			if strings.EqualFold(acc.Provider, "blu") && !strings.EqualFold(acc.Provider, currentAccount.Provider) {
				targetProvider = acc.Provider
				targetAccountID = acc.ID
			}
		}
	}
	for _, acc := range ownAccounts {
		if targetProvider != "" {
			break
		}
		provUpper := strings.ToUpper(acc.Provider)
		nameUpper := strings.ToUpper(acc.Name)

		if (provUpper != "" && (strings.Contains(descUpper, "| "+provUpper) || strings.Contains(descUpper, " "+provUpper+" ") || strings.HasSuffix(descUpper, " "+provUpper))) ||
			(nameUpper != "" && strings.Contains(descUpper, nameUpper)) ||
			(cpBankUpper != "" && (strings.Contains(cpBankUpper, provUpper) || strings.Contains(cpBankUpper, nameUpper))) {
			if !strings.EqualFold(acc.Provider, currentAccount.Provider) {
				targetProvider = acc.Provider
				targetAccountID = acc.ID
				break
			}
		}
	}

	// If counterparty matches owner or own account number, this is definitely a self-transfer
	if matchesOwner || matchesOwnAccountNo {
		info.IsSelfTransfer = true
		// An account-number match names the exact account; the bank-name guess is only a
		// fallback ("BCA Digital" would otherwise be read as the BCA account, not Blu).
		if !matchesOwnAccountNo {
			info.TargetProvider = targetProvider
			info.TargetAccountID = targetAccountID
		}
		return info
	}

	// 5. Incoming row from another own bank where description indicates our bank
	// e.g. on SeaBank: "Transfer Masuk | BCA Digital 001122334455"
	if info.IsIncoming && (strings.Contains(descUpper, "BCA DIGITAL") || strings.Contains(descUpper, "BLU")) {
		info.IsSelfTransfer = true
		info.TargetProvider = "blu"
		for _, acc := range ownAccounts {
			if strings.EqualFold(acc.Provider, "blu") {
				info.TargetAccountID = acc.ID
				break
			}
		}
		return info
	}

	return info
}

// minCutOffNameLen is the shortest cut-off name taken as the owner's: shorter prefixes
// ("JANE", "JANE DOE" of "JANE DOE SMITH") could just as well be someone else.
const minCutOffNameLen = 12

// isCutOffName reports whether name is the owner's name cut off by the bank, e.g. BCA
// prints at most 18 characters ("JANE DOE SMITHERSO" for "JANE DOE SMITHERSON").
func isCutOffName(name, owner string) bool {
	return len(name) >= minCutOffNameLen && len(name) < len(owner) && strings.HasPrefix(owner, name)
}
