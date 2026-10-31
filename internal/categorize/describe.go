package categorize

import (
	"strings"
	"unicode"
)

// Segments that carry no information about the merchant (the source account itself).
var genericSegments = map[string]bool{
	"bluaccount": true,
}

// isGenericSegment reports whether a segment names the source account or card
// ("Garuda x bluDebit Card - •••• 0000") rather than the merchant.
func isGenericSegment(text string) bool {
	lower := strings.ToLower(text)
	return genericSegments[lower] || strings.Contains(text, "•") || strings.Contains(lower, "debit card")
}

// genericTypePrefixes start descriptions whose first segment is only the payment type,
// so the merchant is in the next segment ("Pembayaran QRIS | Fore Coffee | ...").
var genericTypePrefixes = []string{"pembayaran", "pembelian", "top up"}

func isGenericType(text string) bool {
	lower := strings.ToLower(text)
	for _, p := range genericTypePrefixes {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	return false
}

// isNoiseToken reports whether a token is a reference number, phone number,
// card number or similar identifier that differs per transaction.
func isNoiseToken(tok string) bool {
	upper := strings.ToUpper(tok)
	if strings.HasPrefix(upper, "REF-") {
		return true
	}
	digits, letters := 0, 0
	allUpperOrDigit := true
	for _, r := range tok {
		switch {
		case unicode.IsDigit(r):
			digits++
		case unicode.IsLetter(r):
			letters++
			if unicode.IsLower(r) {
				allUpperOrDigit = false
			}
		}
	}
	if digits >= 5 {
		return true
	}
	// Opaque codes such as BLUKKMAPP26AP: long, upper-case, with digits mixed in.
	return digits > 0 && letters > 0 && allUpperOrDigit && len(tok) >= 10
}

func isPunctuation(tok string) bool {
	return strings.Trim(tok, "-–—·:#,.") == ""
}

// segmentRuns splits a description segment into runs of consecutive meaningful tokens.
func segmentRuns(seg string) [][]string {
	var runs [][]string
	var cur []string
	for _, tok := range strings.Fields(seg) {
		if isNoiseToken(tok) {
			if len(cur) > 0 {
				runs = append(runs, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, tok)
	}
	if len(cur) > 0 {
		runs = append(runs, cur)
	}
	// Drop dangling separators left behind by removed tokens ("Flazz BCA -").
	for i, run := range runs {
		for len(run) > 0 && isPunctuation(run[len(run)-1]) {
			run = run[:len(run)-1]
		}
		for len(run) > 0 && isPunctuation(run[0]) {
			run = run[1:]
		}
		runs[i] = run
	}
	out := runs[:0]
	for _, run := range runs {
		if len(run) > 0 {
			out = append(out, run)
		}
	}
	return out
}

type descSegment struct {
	runs [][]string
}

func (s descSegment) text() string {
	parts := make([]string, len(s.runs))
	for i, run := range s.runs {
		parts[i] = strings.Join(run, " ")
	}
	return strings.Join(parts, " ")
}

func parseSegments(raw string) []descSegment {
	parts := strings.Split(raw, "|")
	// Blu descriptions end in a per-transaction reference: "Type | Counterparty | Ref".
	if len(parts) >= 3 {
		parts = parts[:len(parts)-1]
	}
	var segs []descSegment
	for _, p := range parts {
		runs := segmentRuns(p)
		if len(runs) == 0 {
			continue
		}
		segs = append(segs, descSegment{runs: runs})
	}
	return segs
}

// CleanDescription turns a raw bank description into a readable label with reference
// numbers removed, so repeated payments to the same place group together.
// "Top Up E-Wallet | OVO 081200000001 | 1785..." -> "Top Up E-Wallet · OVO".
func CleanDescription(raw string) string {
	segs := parseSegments(raw)
	var parts []string
	for _, s := range segs {
		t := s.text()
		if isGenericSegment(t) {
			continue
		}
		parts = append(parts, t)
	}
	if len(parts) == 0 {
		return strings.TrimSpace(raw)
	}
	return strings.Join(parts, " · ")
}

// RulePattern suggests the text a saved rule should match so that it also catches
// future transactions from the same place. The result is always a substring of raw,
// because rules match by substring.
// "Pembayaran QRIS | PT Tokopedia 59400 | 0467..." -> "PT Tokopedia".
func RulePattern(raw string) string {
	var segs []descSegment
	for _, s := range parseSegments(raw) {
		if !isGenericSegment(s.text()) {
			segs = append(segs, s)
		}
	}
	if len(segs) == 0 {
		return strings.TrimSpace(raw)
	}
	// After a bare payment type the merchant is in the next segment; otherwise the
	// first segment already names it ("Transaksi Debit di AGODA.COM", "Tarik Tunai").
	chosen := segs[0]
	if len(segs) >= 2 && isGenericType(segs[0].text()) {
		chosen = segs[1]
	}
	lowerRaw := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	best := ""
	for _, run := range chosen.runs {
		candidate := strings.Join(run, " ")
		if len(candidate) > len(best) && strings.Contains(lowerRaw, strings.ToLower(candidate)) {
			best = candidate
		}
	}
	if best == "" {
		return strings.TrimSpace(raw)
	}
	return best
}

// senderStopWords end a sender name inside a counterparty field such as
// "JANE DOE Bank Lampung 3..." or "JANE DOE Jago 1081...".
var senderStopWords = map[string]bool{
	"BANK": true, "JAGO": true, "BCA": true, "BRI": true, "BNI": true, "MANDIRI": true,
	"SEABANK": true, "CIMB": true, "PERMATA": true, "DANAMON": true, "BSI": true, "BTN": true,
	"GOPAY": true, "OVO": true,
}

// IncomeSender names who an incoming payment came from:
// "Dana Masuk dari JANE DOE | SEABANK | ..." -> "JANE DOE" (Blu), or the name part of the
// counterparty field (Jago). Transfers that carry only the sending bank and account are
// named by bank and the account's last four digits ("BRI ••1234"), so each sending
// account groups on its own; anything else falls back to the cleaned description.
func IncomeSender(raw, counterpartyName, counterpartyBank, counterpartyAccount string) string {
	const marker = "DANA MASUK DARI "
	if idx := strings.Index(strings.ToUpper(raw), marker); idx >= 0 {
		name := strings.TrimSpace(strings.Split(raw[idx+len(marker):], "|")[0])
		if name != "" {
			return name
		}
	}
	if cp := strings.TrimSpace(counterpartyName); cp != "" {
		var name []string
		for _, tok := range strings.Fields(cp) {
			if senderStopWords[strings.ToUpper(tok)] || strings.IndexFunc(tok, unicode.IsDigit) >= 0 {
				break
			}
			name = append(name, tok)
		}
		if len(name) > 0 {
			return strings.Join(name, " ")
		}
		return cp
	}
	bank := strings.TrimSpace(counterpartyBank)
	digits := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, counterpartyAccount)
	switch {
	case bank != "" && len(digits) >= 4:
		return bank + " ••" + digits[len(digits)-4:]
	case bank != "":
		return bank
	}
	return CleanDescription(raw)
}
