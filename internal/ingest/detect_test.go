package ingest_test

import (
	"bytes"
	"compress/zlib"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/edrfln/spending-analyzer/internal/ingest"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func findProjectRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)

	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find go.mod in ancestors")
		}
		dir = parent
	}
}

func TestDetectFormat_BluCSV(t *testing.T) {
	root := findProjectRoot(t)
	csvPath := filepath.Join(root, "testdata", "blu_sept_2026.csv")

	data, err := os.ReadFile(csvPath)
	require.NoError(t, err)

	format, err := ingest.DetectFormat(data)
	require.NoError(t, err)
	assert.Equal(t, ingest.FormatBluCSV, format)
}

func TestDetectFormat_JagoPDF(t *testing.T) {
	root := findProjectRoot(t)
	pdfPath := filepath.Join(root, "parsers", "tests", "golden", "jago_sample.pdf")

	data, err := os.ReadFile(pdfPath)
	require.NoError(t, err)

	format, err := ingest.DetectFormat(data)
	require.NoError(t, err)
	assert.Equal(t, ingest.FormatJagoPDF, format)
}

// GoPay rows name the bank that paid, so "Jago" appears in the text; it must still read as GoPay.
func TestDetectFormat_GoPayPDF(t *testing.T) {
	root := findProjectRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "parsers", "tests", "golden", "gopay_sample.pdf"))
	require.NoError(t, err)

	format, err := ingest.DetectFormat(data)
	require.NoError(t, err)
	assert.Equal(t, ingest.FormatGoPayPDF, format)
}

// BCA rows can name a Jago account, so the BCA table header must win over "jago".
func TestDetectFormat_BCAPDF(t *testing.T) {
	root := findProjectRoot(t)
	data, err := os.ReadFile(filepath.Join(root, "parsers", "tests", "golden", "bca_sample.pdf"))
	require.NoError(t, err)

	format, err := ingest.DetectFormat(data)
	require.NoError(t, err)
	assert.Equal(t, ingest.FormatBCAPDF, format)
}

func TestDetectFormat_SeaBankPDF(t *testing.T) {
	root := findProjectRoot(t)
	pdfPath := filepath.Join(root, "parsers", "tests", "golden", "seabank_sample.pdf")

	data, err := os.ReadFile(pdfPath)
	require.NoError(t, err)

	format, err := ingest.DetectFormat(data)
	require.NoError(t, err)
	assert.Equal(t, ingest.FormatSeaBankPDF, format)
}

func TestDetectFormat_EmptyAndUnsupported(t *testing.T) {
	// Empty file
	_, err := ingest.DetectFormat([]byte{})
	require.ErrorIs(t, err, ingest.ErrEmptyFile)

	// UTF-8 BOM only
	_, err = ingest.DetectFormat([]byte("\xef\xbb\xbf"))
	require.ErrorIs(t, err, ingest.ErrEmptyFile)

	// Unrecognized content
	_, err = ingest.DetectFormat([]byte("Hello world, this is just some random text file."))
	require.ErrorIs(t, err, ingest.ErrUnsupportedFormat)

	// Unrecognized PDF
	unrecognizedPDF := []byte("%PDF-1.4\n1 0 obj\n<<\n>>\nendobj\ntrailer\n<<\n>>\n%%EOF")
	_, err = ingest.DetectFormat(unrecognizedPDF)
	require.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
}

func TestDetectFormat_DecompressionBomb(t *testing.T) {
	// Construct a synthetic PDF containing a zlib bomb (50MB of zeros compressed to ~50KB)
	var bomb bytes.Buffer
	zw := zlib.NewWriter(&bomb)
	_, err := zw.Write(make([]byte, 50*1024*1024))
	require.NoError(t, err)
	require.NoError(t, zw.Close())

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n1 0 obj\n<< /Length 12345 >>\nstream\n")
	pdf.Write(bomb.Bytes())
	pdf.WriteString("\nendstream\nendobj\ntrailer\n<<>>\n%%EOF")

	start := time.Now()
	format, err := ingest.DetectFormat(pdf.Bytes())
	duration := time.Since(start)

	assert.ErrorIs(t, err, ingest.ErrUnsupportedFormat)
	assert.Equal(t, ingest.FormatUnknown, format)
	assert.Less(t, duration, 500*time.Millisecond, "decompression must be bounded and return promptly")
}
