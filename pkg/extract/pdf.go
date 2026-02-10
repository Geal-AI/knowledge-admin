package extract

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"github.com/ledongthuc/pdf"
)

// PDFResult contains extracted content from a PDF
type PDFResult struct {
	Text      string
	PageCount int
}

// ExtractPDF extracts text content from a PDF file
func ExtractPDF(r io.ReaderAt, size int64) (*PDFResult, error) {
	reader, err := pdf.NewReader(r, size)
	if err != nil {
		return nil, fmt.Errorf("failed to open PDF: %w", err)
	}

	pageCount := reader.NumPage()
	if pageCount == 0 {
		return nil, fmt.Errorf("PDF has no pages")
	}

	var textBuilder strings.Builder

	for i := 1; i <= pageCount; i++ {
		page := reader.Page(i)
		if page.V.IsNull() {
			continue
		}

		text, err := extractPageText(page)
		if err != nil {
			// Log but continue with other pages
			continue
		}

		if text != "" {
			if textBuilder.Len() > 0 {
				textBuilder.WriteString("\n\n")
			}
			textBuilder.WriteString(text)
		}
	}

	result := &PDFResult{
		Text:      strings.TrimSpace(textBuilder.String()),
		PageCount: pageCount,
	}

	if result.Text == "" {
		return nil, fmt.Errorf("no text content could be extracted from PDF")
	}

	return result, nil
}

// extractPageText extracts text from a single PDF page
func extractPageText(page pdf.Page) (string, error) {
	texts := page.Content().Text
	if len(texts) == 0 {
		return "", nil
	}

	var buf bytes.Buffer
	var lastY float64
	var lastX float64

	for i, text := range texts {
		if i > 0 {
			// Add newline if Y position changed significantly (new line)
			if lastY-text.Y > 10 || text.Y-lastY > 10 {
				buf.WriteString("\n")
			} else if text.X-lastX > 5 {
				// Add space if X position jumped (word spacing)
				buf.WriteString(" ")
			}
		}

		buf.WriteString(text.S)
		lastY = text.Y
		lastX = text.X + float64(len(text.S))*text.FontSize*0.5 // Approximate
	}

	return strings.TrimSpace(buf.String()), nil
}

// ExtractPDFFromBytes extracts text from PDF bytes
func ExtractPDFFromBytes(data []byte) (*PDFResult, error) {
	reader := bytes.NewReader(data)
	return ExtractPDF(reader, int64(len(data)))
}
