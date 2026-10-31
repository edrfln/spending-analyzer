package categorize

import "testing"

func TestIncomeSender(t *testing.T) {
	tests := []struct {
		raw, counterparty, bank, account, want string
	}{
		{"Dana Masuk dari JANE DOE | SEABANK | 1780000000000001", "", "", "", "JANE DOE"},
		{"Dana Masuk dari TOKO CONTOH PERKASA P | BCA | 1780000000000002", "", "", "", "TOKO CONTOH PERKASA P"},
		{"Transfer Masuk ID# 260101JAGBIDJA00000001", "JOHN ROE Bank Lampung 3000000001", "", "", "JOHN ROE"},
		{"Transfer Masuk ID# 260101JAGBIDJA00000002", "MARY SMITH Jago 100000000001", "", "", "MARY SMITH"},
		// Only the sending bank and account are known: name it by both, masked.
		{"Transfer Masuk ID# 260101JAGBIDJA00000003", "", "BRI", "210000001234", "BRI ••1234"},
		{"Transfer Masuk ID# 260101JAGBIDJA00000004", "", "Dana", "", "Dana"},
		{"Transfer Masuk ID# 260101JAGBIDJA00000005", "", "", "", "Transfer Masuk ID#"},
		{"KOR TAPCASH | Nota Kredit", "", "", "", "KOR TAPCASH · Nota Kredit"},
	}
	for _, tt := range tests {
		if got := IncomeSender(tt.raw, tt.counterparty, tt.bank, tt.account); got != tt.want {
			t.Errorf("IncomeSender(%q, %q, %q, %q) = %q, want %q", tt.raw, tt.counterparty, tt.bank, tt.account, got, tt.want)
		}
	}
}
