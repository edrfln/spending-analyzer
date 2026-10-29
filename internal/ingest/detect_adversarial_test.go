package ingest_test

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Experiment 1: Decompression Bomb Attacks
func TestDetectFormat_Adversarial_DecompressionBombs(t *testing.T) {
	t.Run("100MB compressed zero-byte single stream deflate bomb", func(t *testing.T) {
		// Construct 100MB of zeros compressed into a tiny deflate stream (~100KB)
		var bomb bytes.Buffer
		zw := zlib.NewWriter(&bomb)
		zeroChunk := make([]byte, 10*1024*1024) // 10MB chunk
		for i := 0; i < 10; i++ {
			_, err := zw.Write(zeroChunk)
			require.NoError(t, err)
		}
		require.NoError(t, zw.Close())

		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n1 0 obj\n<< /Length 104857600 /Filter /FlateDecode >>\nstream\n")
		pdf.Write(bomb.Bytes())
		pdf.WriteString("\nendstream\nendobj\ntrailer\n<<>>\n%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond, "must complete in <500ms; actual: %v", duration)
	})

	t.Run("Multi-stream decompression bomb (20 streams x 10MB = 200MB uncompressed)", func(t *testing.T) {
		var singleBomb bytes.Buffer
		zw := zlib.NewWriter(&singleBomb)
		_, err := zw.Write(make([]byte, 10*1024*1024))
		require.NoError(t, err)
		require.NoError(t, zw.Close())
		singleBombBytes := singleBomb.Bytes()

		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n")
		for i := 0; i < 20; i++ {
			pdf.WriteString(fmt.Sprintf("%d 0 obj\n<< /Filter /FlateDecode >>\nstream\n", i+1))
			pdf.Write(singleBombBytes)
			pdf.WriteString("\nendstream\nendobj\n")
		}
		pdf.WriteString("trailer\n<<>>\n%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond, "must terminate extraction once maxTotalExtractedBytes reached; actual: %v", duration)
	})

	t.Run("100MB uncompressed raw stream", func(t *testing.T) {
		// A stream that contains 50MB of raw bytes (not compressed)
		rawStream := make([]byte, 50*1024*1024)
		for i := range rawStream {
			rawStream[i] = byte('A' + (i % 26))
		}

		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n1 0 obj\n<< /Length 52428800 >>\nstream\n")
		pdf.Write(rawStream)
		pdf.WriteString("\nendstream\nendobj\ntrailer\n<<>>\n%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond, "uncompressed stream fallback must be bounded; actual: %v", duration)
	})

	t.Run("Nested ASCII85 + zlib bomb", func(t *testing.T) {
		// 20MB of zeros -> zlib -> ascii85
		var zlibBuf bytes.Buffer
		zw := zlib.NewWriter(&zlibBuf)
		_, err := zw.Write(make([]byte, 20*1024*1024))
		require.NoError(t, err)
		require.NoError(t, zw.Close())

		// Manual ASCII85 encode or raw wrap
		// In ASCII85, 4 zero bytes encode to 'z'
		// A stream of zeros compresses to zlib header + deflated zeros.
		// Let's create an Adobe ASCII85 stream
		var a85Buf bytes.Buffer
		a85Buf.WriteString("<~")
		// Write zlib bytes wrapped
		a85Buf.Write(zlibBuf.Bytes())
		a85Buf.WriteString("~>")

		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n1 0 obj\n<< /Filter [/ASCII85Decode /FlateDecode] >>\nstream\n")
		pdf.Write(a85Buf.Bytes())
		pdf.WriteString("\nendstream\nendobj\ntrailer\n<<>>\n%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond, "nested ascii85/zlib bomb must return promptly; actual: %v", duration)
	})
}

// Experiment 2: Malformed / Truncated Stream Stress
func TestDetectFormat_Adversarial_MalformedAndTruncatedStreams(t *testing.T) {
	t.Run("Truncated zlib header - 0 bytes", func(t *testing.T) {
		pdf := []byte("%PDF-1.4\nstream\n\nendstream\n%%EOF")
		format, err := ingest.DetectFormat(pdf)
		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
	})

	t.Run("Truncated zlib header - 1 byte", func(t *testing.T) {
		pdf := []byte("%PDF-1.4\nstream\n\x78\nendstream\n%%EOF")
		format, err := ingest.DetectFormat(pdf)
		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
	})

	t.Run("Invalid zlib header - 2 corrupt bytes", func(t *testing.T) {
		pdf := []byte("%PDF-1.4\nstream\n\xff\xffpayloadpayload\nendstream\n%%EOF")
		format, err := ingest.DetectFormat(pdf)
		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
	})

	t.Run("Valid zlib header followed by corrupted payload", func(t *testing.T) {
		// Valid header 0x78 0x9c followed by corrupted deflate payload
		pdf := []byte("%PDF-1.4\nstream\n\x78\x9c\xff\xff\x00\x01corrupted stream payload\nendstream\n%%EOF")
		format, err := ingest.DetectFormat(pdf)
		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
	})

	t.Run("Corrupted ASCII85 delimiters and invalid chars", func(t *testing.T) {
		testCases := []struct {
			name    string
			payload string
		}{
			{"Illegal characters outside ascii85 range", "<~ \x00\xff\xfe\x80 ~>"},
			{"Misplaced z characters", "<~ zz!#$ ~>"},
			{"Incomplete 5-tuple without end delimiter", "<~ 123"},
			{"Unmatched opening tag", "<~ abcdef"},
			{"Unmatched closing tag", "abcdef ~>"},
			{"Huge corrupted ASCII85 stream (1MB of invalid bytes)", "<~ " + strings.Repeat("!~z\xff\x00", 200000) + " ~>"},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				pdf := []byte("%PDF-1.4\nstream\n" + tc.payload + "\nendstream\n%%EOF")
				format, err := ingest.DetectFormat(pdf)
				assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
				assert.Equal(t, ingest.FormatUnknown, format)
			})
		}
	})

	t.Run("Missing endstream tags", func(t *testing.T) {
		testCases := []struct {
			name string
			pdf  []byte
		}{
			{"Stream starts but EOF reached immediately", []byte("%PDF-1.4\nstream")},
			{"Stream starts with CRLF but EOF reached", []byte("%PDF-1.4\nstream\r\n")},
			{"Stream with unclosed data", []byte("%PDF-1.4\nstream\nsome data that never ends with endstream")},
			{"Stream with fake tag like endstrea without m", []byte("%PDF-1.4\nstream\nsome data endstrea\n%%EOF")},
			{"Stream with endstream in wrong case EndStream", []byte("%PDF-1.4\nstream\nsome data EndStream\n%%EOF")},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				format, err := ingest.DetectFormat(tc.pdf)
				assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
				assert.Equal(t, ingest.FormatUnknown, format)
			})
		}
	})

	t.Run("Missing stream tag", func(t *testing.T) {
		pdf := []byte("%PDF-1.4\n1 0 obj\n<< /Length 100 >>\nno stream here\nendobj\n%%EOF")
		format, err := ingest.DetectFormat(pdf)
		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
	})

	t.Run("Streams exceeding maxTotalExtractedBytes (2MB limit enforcement)", func(t *testing.T) {
		// Construct 10 streams each with 300KB plain text = 3MB total text
		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n")
		chunk := strings.Repeat("Lorem ipsum dolor sit amet. ", 10000) // ~280KB
		for i := 0; i < 10; i++ {
			pdf.WriteString(fmt.Sprintf("%d 0 obj\nstream\n%s\nendstream\nendobj\n", i+1, chunk))
		}
		// In stream 11 (after >2.5MB), inject keyword "jago"
		// Since extraction terminates at 2MB limit, "jago" should NOT be extracted and format must be unsupported
		pdf.WriteString("11 0 obj\nstream\nkantong utama jago\nendstream\nendobj\n")
		pdf.WriteString("%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat, "stream after 2MB limit should be ignored")
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond)
	})

	t.Run("Keywords present in early stream are detected despite total size exceeding limit", func(t *testing.T) {
		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n")
		// Stream 1 contains authentic Jago keyword
		pdf.WriteString("1 0 obj\nstream\nPT Bank Jago Tbk - Kantong Utama\nendstream\nendobj\n")
		// Subsequent streams contain huge text
		chunk := strings.Repeat("padding text ", 20000)
		for i := 2; i <= 10; i++ {
			pdf.WriteString(fmt.Sprintf("%d 0 obj\nstream\n%s\nendstream\nendobj\n", i, chunk))
		}
		pdf.WriteString("%%EOF")

		format, err := ingest.DetectFormat(pdf.Bytes())
		require.NoError(t, err)
		assert.Equal(t, ingest.FormatJagoPDF, format)
	})

	t.Run("Varied stream line terminators (LF, CRLF, CR)", func(t *testing.T) {
		terminators := []string{"\n", "\r\n", "\r"}
		for _, term := range terminators {
			t.Run("Terminator "+term, func(t *testing.T) {
				pdf := []byte("%PDF-1.4" + term + "stream" + term + "pt bank seabank indonesia rekening koran" + term + "endstream" + term + "%%EOF")
				format, err := ingest.DetectFormat(pdf)
				require.NoError(t, err)
				assert.Equal(t, ingest.FormatSeaBankPDF, format)
			})
		}
	})

	t.Run("Thousands of tiny empty streams (stressing stream tag search)", func(t *testing.T) {
		var pdf bytes.Buffer
		pdf.WriteString("%PDF-1.4\n")
		for i := 0; i < 5000; i++ {
			pdf.WriteString("stream\nendstream\n")
		}
		pdf.WriteString("%%EOF")

		start := time.Now()
		format, err := ingest.DetectFormat(pdf.Bytes())
		duration := time.Since(start)

		assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
		assert.Equal(t, ingest.FormatUnknown, format)
		assert.Less(t, duration, 500*time.Millisecond, "5000 empty streams must be processed promptly; actual: %v", duration)
	})
}

// Experiment 3: Authentic Statement Format Detection Reliability
func TestDetectFormat_Adversarial_AuthenticStatementsReliability(t *testing.T) {
	root := findProjectRoot(t)

	t.Run("Authentic Blu CSV", func(t *testing.T) {
		csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")
		data, err := os.ReadFile(csvPath)
		require.NoError(t, err)

		format, err := ingest.DetectFormat(data)
		require.NoError(t, err)
		assert.Equal(t, ingest.FormatBluCSV, format)

		// With UTF-8 BOM prepended
		bomData := append([]byte("\xef\xbb\xbf"), data...)
		formatBOM, errBOM := ingest.DetectFormat(bomData)
		require.NoError(t, errBOM)
		assert.Equal(t, ingest.FormatBluCSV, formatBOM)
	})

	t.Run("Authentic Jago PDF", func(t *testing.T) {
		pdfPath := filepath.Join(root, "parsers", "tests", "golden", "jago_sample.pdf")
		data, err := os.ReadFile(pdfPath)
		require.NoError(t, err)

		format, err := ingest.DetectFormat(data)
		require.NoError(t, err)
		assert.Equal(t, ingest.FormatJagoPDF, format)
	})

	t.Run("Authentic SeaBank PDF", func(t *testing.T) {
		pdfPath := filepath.Join(root, "parsers", "tests", "golden", "seabank_sample.pdf")
		data, err := os.ReadFile(pdfPath)
		require.NoError(t, err)

		format, err := ingest.DetectFormat(data)
		require.NoError(t, err)
		assert.Equal(t, ingest.FormatSeaBankPDF, format)
	})

	t.Run("Authentic Blu CSV with uppercase or mixed case header", func(t *testing.T) {
		csvContent := []byte("BLUACCOUNT STATEMENT\nREKENING / ACCOUNT,TANGGAL / DATE,KETERANGAN,JUMLAH\n123,01/09/2026,SALDO AWAL,1000\n")
		format, err := ingest.DetectFormat(csvContent)
		require.NoError(t, err)
		assert.Equal(t, ingest.FormatBluCSV, format)
	})
}
