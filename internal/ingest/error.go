package ingest

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"

	"github.com/edrfln/spending-analyzer/internal/ingest/blu"
	"github.com/edrfln/spending-analyzer/internal/ingest/pdfparser"
)

// BalanceError represents a failure of the mandatory running balance check:
// previous_balance + amount == balance
type BalanceError struct {
	Page            int    `json:"page"`
	Row             int    `json:"row"`
	PreviousBalance int64  `json:"previous_balance"`
	Amount          int64  `json:"amount"`
	ExpectedBalance int64  `json:"expected_balance"`
	ActualBalance   int64  `json:"actual_balance"`
	Message         string `json:"message"`
}

func (e *BalanceError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("balance check failed on page %d, row %d: previous_balance (%d) + amount (%d) = expected %d, got %d",
		e.Page, e.Row, e.PreviousBalance, e.Amount, e.ExpectedBalance, e.ActualBalance)
}

var (
	// Regex matching Python CLI stderr output:
	// "Balance check failed on page 1, row 2: previous_balance (100000000) + amount (-50000000) = expected 50000000, but got 96020000"
	pdfStderrRegex = regexp.MustCompile(
		`page\s+(\d+),\s*row\s+(\d+):\s*previous_balance\s*\((-?\d+)\)\s*\+\s*amount\s*\((-?\d+)\)\s*=\s*expected\s+(-?\d+),\s*but got\s+(-?\d+)`,
	)

	// Regex matching Go re-validation in pdfparser:
	// "Go re-validation failed on row 2: prev (100000000) + amount (-50000000) != balance (96020000)"
	pdfGoRevalRegex = regexp.MustCompile(
		`row\s+(\d+):\s*prev\s*\((-?\d+)\)\s*\+\s*amount\s*\((-?\d+)\)\s*!=\s*balance\s*\((-?\d+)\)`,
	)
)

// AsBalanceError inspects err and maps parser-specific balance errors into *BalanceError.
// It returns (balErr, true) if err is a balance check failure, or (nil, false) otherwise.
func AsBalanceError(err error) (*BalanceError, bool) {
	if err == nil {
		return nil, false
	}

	var direct *BalanceError
	if errors.As(err, &direct) {
		return direct, true
	}

	var bluErr *blu.BalanceMismatchError
	if errors.As(err, &bluErr) {
		return &BalanceError{
			Page:            1, // CSV statements have single logical page
			Row:             bluErr.Row,
			PreviousBalance: bluErr.PreviousBalance,
			Amount:          bluErr.Amount,
			ExpectedBalance: bluErr.ExpectedBalance,
			ActualBalance:   bluErr.ActualBalance,
			Message:         bluErr.Error(),
		}, true
	}

	if errors.Is(err, pdfparser.ErrBalanceCheckFailed) {
		errStr := err.Error()

		// Attempt to extract structured fields from Python stderr
		if m := pdfStderrRegex.FindStringSubmatch(errStr); len(m) == 7 {
			page, _ := strconv.Atoi(m[1])
			row, _ := strconv.Atoi(m[2])
			prev, _ := strconv.ParseInt(m[3], 10, 64)
			amt, _ := strconv.ParseInt(m[4], 10, 64)
			exp, _ := strconv.ParseInt(m[5], 10, 64)
			act, _ := strconv.ParseInt(m[6], 10, 64)
			return &BalanceError{
				Page:            page,
				Row:             row,
				PreviousBalance: prev,
				Amount:          amt,
				ExpectedBalance: exp,
				ActualBalance:   act,
				Message:         errStr,
			}, true
		}

		// Attempt to extract structured fields from Go re-validation
		if m := pdfGoRevalRegex.FindStringSubmatch(errStr); len(m) == 5 {
			row, _ := strconv.Atoi(m[1])
			prev, _ := strconv.ParseInt(m[2], 10, 64)
			amt, _ := strconv.ParseInt(m[3], 10, 64)
			act, _ := strconv.ParseInt(m[4], 10, 64)
			return &BalanceError{
				Page:            1,
				Row:             row,
				PreviousBalance: prev,
				Amount:          amt,
				ExpectedBalance: prev + amt,
				ActualBalance:   act,
				Message:         errStr,
			}, true
		}

		// Fallback for unparsed balance check failure
		return &BalanceError{
			Page:    1,
			Row:     1,
			Message: errStr,
		}, true
	}

	return nil, false
}

// IsBalanceError reports whether err represents a running balance failure.
func IsBalanceError(err error) bool {
	_, ok := AsBalanceError(err)
	return ok
}
