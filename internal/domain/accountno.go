package domain

import "strings"

// NormalizeAccountNo keeps only the digits of a bank account number, so "0012 3456-7890"
// and "001234567890" compare equal. Leading zeros are significant and kept.
func NormalizeAccountNo(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}
