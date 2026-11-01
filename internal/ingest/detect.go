package ingest

import (
	"bytes"
	"compress/zlib"
	"encoding/ascii85"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Format represents a supported bank statement format.
type Format string

const (
	FormatBluCSV     Format = "blu"
	FormatJagoPDF    Format = "jago"
	FormatSeaBankPDF Format = "seabank"
	FormatSaquPDF    Format = "saqu"
	FormatBCAPDF     Format = "bca"
	FormatGoPayPDF   Format = "gopay"
	FormatAutoPDF    Format = "auto" // PDF whose provider is resolved by the Python parser
	FormatUnknown    Format = "unknown"
)

var (
	// ErrPasswordRequired means the statement PDF is encrypted and no password, or the
	// wrong one, was supplied.
	ErrPasswordRequired  = errors.New("statement is password-protected or the password is wrong")
	ErrUnsupportedFormat = errors.New("unsupported statement format")
	ErrEmptyFile         = errors.New("empty statement file")
	ErrAccountMismatch   = errors.New("account does not match statement provider")
	ErrParseFailed       = errors.New("statement parsing failed")
	ErrResolveAccount    = errors.New("resolving account failed")
)

const (
	// maxDecompressedBytes limits decompression per stream to protect against decompression bombs.
	maxDecompressedBytes = 512 * 1024 // 512 KB per stream

	// maxTotalExtractedBytes limits total text accumulated during PDF format detection.
	maxTotalExtractedBytes = 2 * 1024 * 1024 // 2 MB total
)

// DetectFormat detects the statement provider from raw file bytes.
func DetectFormat(data []byte) (Format, error) {
	if len(data) == 0 {
		return FormatUnknown, ErrEmptyFile
	}

	// Strip UTF-8 BOM if present
	trimmed := bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	if len(trimmed) == 0 {
		return FormatUnknown, ErrEmptyFile
	}

	// Check if PDF by magic bytes (%PDF-)
	sniffLimit := len(trimmed)
	if sniffLimit > 1024 {
		sniffLimit = 1024
	}
	if bytes.HasPrefix(trimmed, []byte("%PDF-")) || bytes.Contains(trimmed[:sniffLimit], []byte("%PDF-")) {
		pdfText := extractPDFText(trimmed)
		// Checked first: GoPay rows name the bank that paid, so "jago" can appear in its text too.
		if strings.Contains(pdfText, "total coins") ||
			(strings.Contains(pdfText, "metode pembayaran") && strings.Contains(pdfText, "id transaksi")) {
			return FormatGoPayPDF, nil
		}
		// Checked before Jago: a BCA row can name a Jago account. The table header
		// "TANGGAL KETERANGAN CBG MUTASI SALDO" is BCA's own.
		if strings.Contains(pdfText, "keterangan") && strings.Contains(pdfText, "cbg") && strings.Contains(pdfText, "mutasi") {
			return FormatBCAPDF, nil
		}
		if strings.Contains(pdfText, "jago") || strings.Contains(pdfText, "kantong utama") {
			return FormatJagoPDF, nil
		}
		if strings.Contains(pdfText, "seabank") || strings.Contains(pdfText, "rekening koran") || strings.Contains(pdfText, "pt bank seabank indonesia") {
			return FormatSeaBankPDF, nil
		}
		if strings.Contains(pdfText, "bank saqu") || strings.Contains(pdfText, "saku utama") {
			return FormatSaquPDF, nil
		}
		return FormatUnknown, fmt.Errorf("%w: unrecognized PDF statement", ErrUnsupportedFormat)
	}

	// Sniff text content (inspect up to first 8KB)
	textSniffLimit := len(trimmed)
	if textSniffLimit > 8192 {
		textSniffLimit = 8192
	}
	content := strings.ToLower(string(trimmed[:textSniffLimit]))

	if strings.Contains(content, "bluaccount") ||
		(strings.Contains(content, "rekening / account") && strings.Contains(content, "tanggal / date")) {
		return FormatBluCSV, nil
	}

	return FormatUnknown, fmt.Errorf("%w: unrecognized statement content", ErrUnsupportedFormat)
}

func extractPDFText(data []byte) string {
	var sb strings.Builder
	// Write raw bytes up to limit in case there is uncompressed text in header/catalog
	rawLimit := len(data)
	if rawLimit > maxDecompressedBytes {
		rawLimit = maxDecompressedBytes
	}
	sb.Write(data[:rawLimit])

	streamTag := []byte("stream")
	endStreamTag := []byte("endstream")

	offset := 0
	for offset < len(data) && sb.Len() < maxTotalExtractedBytes {
		idx := bytes.Index(data[offset:], streamTag)
		if idx == -1 {
			break
		}
		start := offset + idx + len(streamTag)
		for start < len(data) && (data[start] == '\r' || data[start] == '\n') {
			start++
		}

		endIdx := bytes.Index(data[start:], endStreamTag)
		if endIdx == -1 {
			break
		}
		end := start + endIdx
		streamData := bytes.TrimSpace(data[start:end])

		decompressed := false

		// Attempt 1: Direct zlib decompression
		if zr, err := zlib.NewReader(bytes.NewReader(streamData)); err == nil {
			limited := io.LimitReader(zr, maxDecompressedBytes)
			if decomp, err := io.ReadAll(limited); err == nil {
				sb.Write(decomp)
				decompressed = true
			}
			_ = zr.Close()
		}

		// Attempt 2: Adobe ASCII85 (<~ ... ~>) + zlib decompression
		if !decompressed {
			cleanA85 := bytes.TrimPrefix(streamData, []byte("<~"))
			cleanA85 = bytes.TrimSuffix(cleanA85, []byte("~>"))
			cleanA85 = bytes.TrimSpace(cleanA85)

			a85Dec := ascii85.NewDecoder(bytes.NewReader(cleanA85))
			limitedA85 := io.LimitReader(a85Dec, maxDecompressedBytes)
			if a85Bytes, err := io.ReadAll(limitedA85); err == nil {
				if zr, err := zlib.NewReader(bytes.NewReader(a85Bytes)); err == nil {
					limited := io.LimitReader(zr, maxDecompressedBytes)
					if decomp, err := io.ReadAll(limited); err == nil {
						sb.Write(decomp)
						decompressed = true
					}
					_ = zr.Close()
				}
			}
		}

		// Fallback: If not compressed, stream may contain plain text
		if !decompressed {
			if len(streamData) > maxDecompressedBytes {
				sb.Write(streamData[:maxDecompressedBytes])
			} else {
				sb.Write(streamData)
			}
		}

		offset = end + len(endStreamTag)
	}

	return strings.ToLower(sb.String())
}
