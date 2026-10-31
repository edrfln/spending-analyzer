package categorize

import (
	"strings"
	"testing"
)

func TestCleanDescriptionAndRulePattern(t *testing.T) {
	tests := []struct {
		raw     string
		clean   string
		pattern string
	}{
		{"Top Up E-Wallet | OVO 081200000001 | 17800000000000000001", "Top Up E-Wallet · OVO", "OVO"},
		{"Pembayaran QRIS | PT Tokopedia 59400 | 0460000000a0aaa00001", "Pembayaran QRIS · PT Tokopedia", "PT Tokopedia"},
		{"Pembayaran QRIS | KK.TOKO.CONTOH 000800000000001 | 04900000000000000001", "Pembayaran QRIS · KK.TOKO.CONTOH", "KK.TOKO.CONTOH"},
		{"Beli Valas - Dolar AS | bluAccount | X1790000000000001", "Beli Valas - Dolar AS", "Beli Valas - Dolar AS"},
		{"Pembayaran QRIS | Arrabox G500000001 | XxAbCdEfGhIjk5a00001", "Pembayaran QRIS · Arrabox", "Arrabox"},
		{"Top Up Uang Elektronik | Flazz BCA - 0145000000000001 | 1789000000000001", "Top Up Uang Elektronik · Flazz BCA", "Flazz BCA"},
		{"Pembayaran QRIS | A&W RESTAURANT | REF-AW001", "Pembayaran QRIS · A&W RESTAURANT", "A&W RESTAURANT"},
		{"Pembelian Paket Data | INDOSAT 081234567890 | REF-IS004", "Pembelian Paket Data · INDOSAT", "INDOSAT"},
		{"Cashback | BLUKKMAPP26AP", "Cashback", "Cashback"},
		{"Klik Indomaret | BLU260906133333132035", "Klik Indomaret", "Klik Indomaret"},
		{"Pay - Domino's Pizza #F-88231 (Lunch)", "Pay - Domino's Pizza (Lunch)", "Pay - Domino's Pizza"},
		{"Bunga Kantong", "Bunga Kantong", "Bunga Kantong"},
		{"1234567890", "1234567890", "1234567890"},
		{"Transaksi Debit di AGODA.COM HOTEL CONTOH | Garuda x bluDebit Card - •••• •••• •••• 0000 | 600000000001", "Transaksi Debit di AGODA.COM HOTEL CONTOH", "Transaksi Debit di AGODA.COM HOTEL CONTOH"},
		{"Tarik Tunai | A1B2 | 1780000000000003", "Tarik Tunai · A1B2", "Tarik Tunai"},
		{"Penempatan bluDeposit 1 bulan | bluDeposit bluDeposit 1", "Penempatan bluDeposit 1 bulan · bluDeposit bluDeposit 1", "Penempatan bluDeposit 1 bulan"},
		{"Alfagift | T-260101-ABCDEFG", "Alfagift", "Alfagift"},
		{"Pembelian Pulsa | THREE 089512345678 | 1780000000000000", "Pembelian Pulsa · THREE", "THREE"},
	}
	for _, tt := range tests {
		if got := CleanDescription(tt.raw); got != tt.clean {
			t.Errorf("CleanDescription(%q) = %q, want %q", tt.raw, got, tt.clean)
		}
		got := RulePattern(tt.raw)
		if got != tt.pattern {
			t.Errorf("RulePattern(%q) = %q, want %q", tt.raw, got, tt.pattern)
		}
		if !strings.Contains(strings.ToLower(tt.raw), strings.ToLower(got)) {
			t.Errorf("RulePattern(%q) = %q is not a substring, so a rule would never match", tt.raw, got)
		}
	}
}
