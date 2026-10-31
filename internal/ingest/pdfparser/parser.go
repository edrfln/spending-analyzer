package pdfparser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/edrfln/spending-analyzer/internal/domain"
)

// ErrBalanceCheckFailed is returned when the PDF parser reports exit code 2.
var ErrBalanceCheckFailed = errors.New("balance check failed")

type rawOutput struct {
	Account struct {
		Provider    string  `json:"provider"`
		AccountNo   *string `json:"account_no"`
		AccountName *string `json:"account_name"`
	} `json:"account"`
	PeriodStart    string `json:"period_start"`
	PeriodEnd      string `json:"period_end"`
	OpeningBalance int64  `json:"opening_balance"`
	ClosingBalance int64  `json:"closing_balance"`
	ExcludedRows   int    `json:"excluded_rows"`
	PaymentHints   []struct {
		PostedAt string  `json:"posted_at"`
		Amount   int64   `json:"amount"`
		Merchant string  `json:"merchant"`
		Ref      *string `json:"ref"`
	} `json:"payment_hints"`
	Transactions   []struct {
		PostedAt            string  `json:"posted_at"`
		Amount              int64   `json:"amount"`
		Balance             int64   `json:"balance"`
		Description         string  `json:"description"`
		CounterpartyName    *string `json:"counterparty_name"`
		CounterpartyBank    *string `json:"counterparty_bank"`
		CounterpartyAccount *string `json:"counterparty_account"`
		Ref                 *string `json:"ref"`
		Type                *string `json:"type"`
	} `json:"transactions"`
}

// ErrPasswordRequired is returned when the PDF parser reports exit code 3: the statement
// is encrypted and no password, or the wrong one, was given.
var ErrPasswordRequired = errors.New("statement is password-protected or the password is wrong")

// passwordEnv carries the statement password to the parser without exposing it in the
// process arguments.
const passwordEnv = "STATEMENT_PDF_PASSWORD"

// Parse executes the Python statement-parse CLI via uv and returns the ParsedStatement.
func Parse(ctx context.Context, parsersDir, filePath, bank string) (*domain.ParsedStatement, error) {
	return ParseWithPassword(ctx, parsersDir, filePath, bank, "")
}

// ParseWithPassword is Parse for a statement that may be password-protected.
func ParseWithPassword(ctx context.Context, parsersDir, filePath, bank, password string) (*domain.ParsedStatement, error) {
	if bank == "" {
		bank = "auto"
	}

	absFilePath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("resolving absolute file path: %w", err)
	}

	cmd := exec.CommandContext(ctx, "uv", "run", "--directory", parsersDir, "statement-parse", "--bank", bank, absFilePath)
	cmd.Env = os.Environ()
	if password != "" {
		cmd.Env = append(cmd.Env, passwordEnv+"="+password)
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 2 {
			return nil, fmt.Errorf("%w: %s", ErrBalanceCheckFailed, bytes.TrimSpace(stderr.Bytes()))
		}
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 3 {
			return nil, ErrPasswordRequired
		}
		return nil, fmt.Errorf("statement-parse CLI error (exit %v): %s", err, bytes.TrimSpace(stderr.Bytes()))
	}

	var raw rawOutput
	if err := json.Unmarshal(stdout.Bytes(), &raw); err != nil {
		return nil, fmt.Errorf("decoding statement JSON: %w (output: %s)", err, stdout.String())
	}

	pStart, _ := time.Parse(time.RFC3339, raw.PeriodStart)
	pEnd, _ := time.Parse(time.RFC3339, raw.PeriodEnd)

	var acctNo, acctName string
	if raw.Account.AccountNo != nil {
		acctNo = *raw.Account.AccountNo
	}
	if raw.Account.AccountName != nil {
		acctName = *raw.Account.AccountName
	}

	var txns []domain.ParsedTransaction
	var totalIncome, totalExpense int64

	currentBal := raw.OpeningBalance
	for i, t := range raw.Transactions {
		postedAt, err := time.Parse(time.RFC3339, t.PostedAt)
		if err != nil {
			return nil, fmt.Errorf("parsing transaction date %q at row %d: %w", t.PostedAt, i+1, err)
		}

		// Go re-validation of running balance
		expected := currentBal + t.Amount
		if expected != t.Balance {
			return nil, fmt.Errorf("%w: Go re-validation failed on row %d: prev (%d) + amount (%d) != balance (%d)",
				ErrBalanceCheckFailed, i+1, currentBal, t.Amount, t.Balance)
		}
		currentBal = t.Balance

		if t.Amount > 0 {
			totalIncome += t.Amount
		} else {
			totalExpense += -t.Amount
		}

		var cpName, cpBank, cpAccount, ref, txnType string
		if t.CounterpartyName != nil {
			cpName = *t.CounterpartyName
		}
		if t.CounterpartyBank != nil {
			cpBank = *t.CounterpartyBank
		}
		if t.CounterpartyAccount != nil {
			cpAccount = *t.CounterpartyAccount
		}
		if t.Ref != nil {
			ref = *t.Ref
		}
		if t.Type != nil {
			txnType = *t.Type
		}

		txns = append(txns, domain.ParsedTransaction{
			PostedAt:            postedAt,
			AmountMinor:         t.Amount,
			BalanceMinor:        t.Balance,
			RawDescription:      t.Description,
			TxnType:             txnType,
			CounterpartyName:    cpName,
			CounterpartyBank:    cpBank,
			CounterpartyAccount: cpAccount,
			Ref:                 ref,
			Page:                1,
			Row:                 i + 1,
		})
	}

	var hints []domain.ParsedPaymentHint
	for i, h := range raw.PaymentHints {
		postedAt, err := time.Parse(time.RFC3339, h.PostedAt)
		if err != nil {
			return nil, fmt.Errorf("parsing payment hint date %q at hint %d: %w", h.PostedAt, i+1, err)
		}
		hint := domain.ParsedPaymentHint{PostedAt: postedAt, AmountMinor: h.Amount, Merchant: h.Merchant}
		if h.Ref != nil {
			hint.Ref = *h.Ref
		}
		hints = append(hints, hint)
	}

	return &domain.ParsedStatement{
		AccountProvider: raw.Account.Provider,
		AccountNo:       acctNo,
		AccountName:     acctName,
		PeriodStart:     pStart,
		PeriodEnd:       pEnd,
		OpeningBalance:  raw.OpeningBalance,
		ClosingBalance:  raw.ClosingBalance,
		TotalIncome:     totalIncome,
		TotalExpense:    totalExpense,
		ExcludedRows:    raw.ExcludedRows,
		Transactions:    txns,
		PaymentHints:    hints,
	}, nil
}
