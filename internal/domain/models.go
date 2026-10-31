package domain

import "time"

// AccountKind represents whether an account is a bank or an e-wallet.
type AccountKind string

const (
	AccountKindBank    AccountKind = "bank"
	AccountKindEWallet AccountKind = "ewallet"
)

// Account represents a financial account (bank or e-wallet).
type Account struct {
	ID        int64       `json:"id"`
	Provider  string      `json:"provider"`
	AccountNo string      `json:"account_no"`
	Name      string      `json:"name"`
	Kind      AccountKind `json:"kind"`
	IsOwn     bool        `json:"is_own"`
	Tracked   bool        `json:"tracked"`
}

// ImportRecord represents an imported statement file metadata.
type ImportRecord struct {
	ID             int64     `json:"id"`
	AccountID      int64     `json:"account_id"`
	FileHash       string    `json:"file_hash"`
	PeriodStart    time.Time `json:"period_start"`
	PeriodEnd      time.Time `json:"period_end"`
	OpeningBalance int64     `json:"opening_balance"`
	ClosingBalance int64     `json:"closing_balance"`
	ImportedAt     time.Time `json:"imported_at"`
}

// Transaction represents a single transaction line extracted from a statement.
type Transaction struct {
	ID                  int64     `json:"id"`
	AccountID           int64     `json:"account_id"`
	ImportID            int64     `json:"import_id"`
	PostedAt            time.Time `json:"posted_at"`
	AmountMinor         int64     `json:"amount_minor"`  // signed cents: negative for debit/expense, positive for credit/income
	BalanceMinor        int64     `json:"balance_minor"` // cents
	RawDescription      string    `json:"raw_description"`
	TxnType             string    `json:"txn_type"`
	CounterpartyName    string    `json:"counterparty_name,omitempty"`
	CounterpartyBank    string    `json:"counterparty_bank,omitempty"`
	CounterpartyAccount string    `json:"counterparty_account,omitempty"`
	Ref                 string    `json:"ref,omitempty"`
	RowHash             string    `json:"row_hash"`
}

// ParsedStatement represents the normalized in-memory output of any statement parser.
type ParsedStatement struct {
	AccountProvider string
	AccountNo       string
	AccountName     string
	PeriodStart     time.Time
	PeriodEnd       time.Time
	OpeningBalance  int64
	ClosingBalance  int64
	TotalIncome     int64
	TotalExpense    int64
	// ExcludedRows counts statement rows the parser left out on purpose.
	ExcludedRows int
	Transactions []ParsedTransaction
	// PaymentHints name what bank-funded payments in this statement were for.
	PaymentHints []ParsedPaymentHint
}

// ParsedPaymentHint is a payment made through an e-wallet but funded by a bank account. The
// bank's own statement shows the money leaving but not the merchant; this supplies it.
type ParsedPaymentHint struct {
	PostedAt    time.Time
	AmountMinor int64
	Merchant    string
	Ref         string
}

// ParsedTransaction represents an extracted transaction prior to DB insertion.
type ParsedTransaction struct {
	PostedAt            time.Time
	AmountMinor         int64
	BalanceMinor        int64
	RawDescription      string
	TxnType             string
	CounterpartyName    string
	CounterpartyBank    string
	CounterpartyAccount string
	Ref                 string
	Page                int
	Row                 int
}
