package blu

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/edrfln/spending-analyzer/internal/domain"
)

var wibLocation = time.FixedZone("WIB", 7*3600)

// BalanceMismatchError is returned when running balance or footer totals do not balance.
type BalanceMismatchError struct {
	Row             int
	PreviousBalance int64
	Amount          int64
	ExpectedBalance int64
	ActualBalance   int64
	Message         string
}

func (e *BalanceMismatchError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("balance check failed at row %d: previous_balance (%d) + amount (%d) = expected %d, got %d",
		e.Row, e.PreviousBalance, e.Amount, e.ExpectedBalance, e.ActualBalance)
}

// Parse parses a Blu (BCA Digital) CSV statement.
func Parse(r io.Reader) (*domain.ParsedStatement, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, fmt.Errorf("reading blu csv: %w", err)
	}

	// Strip UTF-8 BOM if present
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	csvReader := csv.NewReader(bytes.NewReader(data))
	csvReader.FieldsPerRecord = -1 // Allow variable fields
	csvReader.LazyQuotes = true

	records, err := csvReader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("parsing csv: %w", err)
	}

	var accountNo, accountName string
	var openingBalance, closingBalance, totalIncome, totalExpense int64
	var foundOpening, foundClosing, foundIncome, foundExpense bool

	var parsedTxns []domain.ParsedTransaction
	var headerPassed bool

	for lineIdx, row := range records {
		lineNum := lineIdx + 1
		if len(row) == 0 {
			continue
		}

		firstCell := strings.TrimSpace(row[0])

		// Metadata: Rekening / Account
		if strings.HasPrefix(firstCell, "Rekening / Account") {
			if len(row) >= 3 {
				val := strings.TrimSpace(row[2])
				// Format: bluAccount - 009876543210
				parts := strings.Split(val, "-")
				if len(parts) >= 2 {
					accountName = strings.TrimSpace(parts[0])
					accountNo = strings.TrimSpace(parts[1])
				} else {
					accountName = val
				}
			}
			continue
		}

		// Header row
		if strings.HasPrefix(firstCell, "Tanggal / Date") {
			headerPassed = true
			continue
		}

		// Footer block
		if strings.HasPrefix(firstCell, "Saldo Awal / Initial Balance") {
			if len(row) >= 3 {
				openingBalance, err = parseAmountMinor(row[2])
				if err != nil {
					return nil, fmt.Errorf("line %d: invalid opening balance: %w", lineNum, err)
				}
				foundOpening = true
			}
			continue
		}
		if strings.HasPrefix(firstCell, "Total Pemasukan / Total Income") {
			if len(row) >= 3 {
				totalIncome, err = parseAmountMinor(row[2])
				if err != nil {
					return nil, fmt.Errorf("line %d: invalid total income: %w", lineNum, err)
				}
				foundIncome = true
			}
			continue
		}
		if strings.HasPrefix(firstCell, "Total Pengeluaran / Total Expense") {
			if len(row) >= 3 {
				totalExpense, err = parseAmountMinor(row[2])
				if err != nil {
					return nil, fmt.Errorf("line %d: invalid total expense: %w", lineNum, err)
				}
				foundExpense = true
			}
			continue
		}
		if strings.HasPrefix(firstCell, "Saldo Akhir / Ending Balance") {
			if len(row) >= 3 {
				closingBalance, err = parseAmountMinor(row[2])
				if err != nil {
					return nil, fmt.Errorf("line %d: invalid closing balance: %w", lineNum, err)
				}
				foundClosing = true
			}
			continue
		}

		// Transaction row: starts with DD/MM/YYYY
		if isDateDDMMYYYY(firstCell) {
			if len(row) < 5 {
				return nil, fmt.Errorf("line %d: malformed transaction row with %d columns", lineNum, len(row))
			}

			dateStr := strings.TrimSpace(row[0])
			remarks := strings.TrimSpace(row[1])
			amountStr := strings.TrimSpace(row[2])
			typeStr := strings.TrimSpace(row[3])
			balanceStr := strings.TrimSpace(row[4])

			postedAt, err := time.ParseInLocation("02/01/2006", dateStr, wibLocation)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid date format %q: %w", lineNum, dateStr, err)
			}

			amtMinor, err := parseAmountMinor(amountStr)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid amount %q: %w", lineNum, amountStr, err)
			}

			balMinor, err := parseAmountMinor(balanceStr)
			if err != nil {
				return nil, fmt.Errorf("line %d: invalid balance %q: %w", lineNum, balanceStr, err)
			}

			txn := parseRemarks(remarks)
			txn.PostedAt = postedAt
			txn.AmountMinor = amtMinor
			txn.BalanceMinor = balMinor
			txn.RawDescription = remarks
			txn.TxnType = typeStr
			txn.Page = 1
			txn.Row = len(parsedTxns) + 1

			parsedTxns = append(parsedTxns, txn)
		}
	}

	if !headerPassed && len(parsedTxns) == 0 {
		return nil, fmt.Errorf("invalid blu statement: header row not found")
	}

	// Validate running balance
	if foundOpening {
		currentBalance := openingBalance
		var calcIncome, calcExpense int64

		for i, txn := range parsedTxns {
			expected := currentBalance + txn.AmountMinor
			if expected != txn.BalanceMinor {
				return nil, &BalanceMismatchError{
					Row:             i + 1,
					PreviousBalance: currentBalance,
					Amount:          txn.AmountMinor,
					ExpectedBalance: expected,
					ActualBalance:   txn.BalanceMinor,
				}
			}
			currentBalance = txn.BalanceMinor

			if txn.AmountMinor > 0 {
				calcIncome += txn.AmountMinor
			} else {
				calcExpense += -txn.AmountMinor
			}
		}

		if foundClosing && currentBalance != closingBalance {
			return nil, &BalanceMismatchError{
				Row:             len(parsedTxns),
				PreviousBalance: currentBalance,
				ExpectedBalance: closingBalance,
				ActualBalance:   currentBalance,
				Message: fmt.Sprintf("closing balance mismatch: expected %d, computed %d",
					closingBalance, currentBalance),
			}
		}

		if foundIncome && calcIncome != totalIncome {
			return nil, fmt.Errorf("total income mismatch: statement footer has %d, rows sum to %d",
				totalIncome, calcIncome)
		}

		if foundExpense && calcExpense != totalExpense {
			return nil, fmt.Errorf("total expense mismatch: statement footer has %d, rows sum to %d",
				totalExpense, calcExpense)
		}
	}

	var periodStart, periodEnd time.Time
	if len(parsedTxns) > 0 {
		periodStart = parsedTxns[0].PostedAt
		periodEnd = parsedTxns[len(parsedTxns)-1].PostedAt
		// Expand periodEnd to end of day
		periodEnd = time.Date(periodEnd.Year(), periodEnd.Month(), periodEnd.Day(), 23, 59, 59, 0, wibLocation)
	}

	return &domain.ParsedStatement{
		AccountProvider: "blu",
		AccountNo:       accountNo,
		AccountName:     accountName,
		PeriodStart:     periodStart,
		PeriodEnd:       periodEnd,
		OpeningBalance:  openingBalance,
		ClosingBalance:  closingBalance,
		TotalIncome:     totalIncome,
		TotalExpense:    totalExpense,
		Transactions:    parsedTxns,
	}, nil
}

func parseRemarks(remarks string) domain.ParsedTransaction {
	parts := strings.Split(remarks, "|")
	var txn domain.ParsedTransaction
	if len(parts) == 0 {
		return txn
	}

	firstPart := strings.TrimSpace(parts[0])

	// Check if transfer ke ...
	if strings.HasPrefix(strings.ToLower(firstPart), "transfer ke ") {
		txn.CounterpartyName = strings.TrimSpace(firstPart[len("transfer ke "):])
	}

	if len(parts) >= 2 {
		txn.CounterpartyBank = strings.TrimSpace(parts[1])
	}
	if len(parts) >= 3 {
		txn.Ref = strings.TrimSpace(parts[len(parts)-1])
		if len(parts) == 4 {
			txn.CounterpartyAccount = strings.TrimSpace(parts[2])
		}
	} else if len(parts) == 2 {
		// Could be "Klik Indomaret | BLU2609..."
		secondPart := strings.TrimSpace(parts[1])
		if strings.HasPrefix(secondPart, "BLU") {
			txn.Ref = secondPart
		}
	}

	return txn
}

func isDateDDMMYYYY(s string) bool {
	if len(s) != 10 {
		return false
	}
	if s[2] != '/' || s[5] != '/' {
		return false
	}
	for i, c := range s {
		if i == 2 || i == 5 {
			continue
		}
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func parseAmountMinor(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}

	isNegative := false
	if strings.HasPrefix(s, "-") {
		isNegative = true
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}

	s = strings.ReplaceAll(s, " ", "")

	var intPart int64
	var decPart int64

	if idx := strings.Index(s, "."); idx != -1 {
		intStr := s[:idx]
		decStr := s[idx+1:]
		if intStr != "" {
			var err error
			intPart, err = strconv.ParseInt(intStr, 10, 64)
			if err != nil {
				return 0, err
			}
		}
		decPadded := (decStr + "00")[:2]
		var err error
		decPart, err = strconv.ParseInt(decPadded, 10, 64)
		if err != nil {
			return 0, err
		}
	} else {
		var err error
		intPart, err = strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 0, err
		}
	}

	total := intPart*100 + decPart
	if isNegative {
		total = -total
	}
	return total, nil
}
