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
		{"Top Up E-Wallet | OVO 089525694942 | 17858210481310094442", "Top Up E-Wallet · OVO", "OVO"},
		{"Pembayaran QRIS | PT Tokopedia 59400 | 0467807548z5jaa60830", "Pembayaran QRIS · PT Tokopedia", "PT Tokopedia"},
		{"Pembayaran QRIS | KK.PRW.RKPRSWU 000885004126683 | 04993403358233341857", "Pembayaran QRIS · KK.PRW.RKPRSWU", "KK.PRW.RKPRSWU"},
		{"Beli Valas - Dolar AS | bluAccount | X1790664484374146", "Beli Valas - Dolar AS", "Beli Valas - Dolar AS"},
		{"Pembayaran QRIS | Arrabox G510351665 | XxbTpyiVRpfem5a50342", "Pembayaran QRIS · Arrabox", "Arrabox"},
		{"Top Up Uang Elektronik | Flazz BCA - 0145202003911276 | 1789555446431142", "Top Up Uang Elektronik · Flazz BCA", "Flazz BCA"},
		{"Pembayaran QRIS | A&W RESTAURANT | REF-AW001", "Pembayaran QRIS · A&W RESTAURANT", "A&W RESTAURANT"},
		{"Pembelian Paket Data | INDOSAT 085664640935 | REF-IS004", "Pembelian Paket Data · INDOSAT", "INDOSAT"},
		{"Cashback | BLUKKMAPP26AP", "Cashback", "Cashback"},
		{"Klik Indomaret | BLU260906133333132035", "Klik Indomaret", "Klik Indomaret"},
		{"Pay - Domino's Pizza #F-88231 (Lunch)", "Pay - Domino's Pizza (Lunch)", "Pay - Domino's Pizza"},
		{"Bunga Kantong", "Bunga Kantong", "Bunga Kantong"},
		{"1234567890", "1234567890", "1234567890"},
		{"Transaksi Debit di AGODA.COM THE BAY AP | Garuda x bluDebit Card - •••• •••• •••• 0013 | 609215401494", "Transaksi Debit di AGODA.COM THE BAY AP", "Transaksi Debit di AGODA.COM THE BAY AP"},
		{"Tarik Tunai | Z3HH | 1780186556453828", "Tarik Tunai · Z3HH", "Tarik Tunai"},
		{"Penempatan bluDeposit 1 bulan | bluDeposit bluDeposit 1", "Penempatan bluDeposit 1 bulan · bluDeposit bluDeposit 1", "Penempatan bluDeposit 1 bulan"},
		{"Alfagift | T-260102-AGDGGZW", "Alfagift", "Alfagift"},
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
