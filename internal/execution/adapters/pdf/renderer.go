// Package pdf makes the PDF of a report with gopdf (ADR-0106).
package pdf

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/signintech/gopdf"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"

	"github.com/Morraban-Grid/aion-grid/internal/execution/domain"
)

// The page, in points. A4 is 595.28 x 841.89.
const (
	pageWidth   = 595.28
	pageHeight  = 841.89
	margin      = 57.0
	footer      = 36.0 // from the bottom edge to the number of the page
	bodyBottom  = pageHeight - margin - 14
	contentSize = pageWidth - 2*margin

	regular = "regular"
	bold    = "bold"

	titleSize   = 20.0
	headingSize = 14.0
	textSize    = 11.0
	cellSize    = 9.0
	footerSize  = 9.0
	leading     = 1.35 // line height over font size
	padding     = 4.0  // inside a cell
	spaceAfter  = 8.0
	tabWidth    = "    "
)

// Renderer makes PDFs. It has no state, so one can serve many tasks at once.
type Renderer struct{}

// New returns a renderer.
func New() *Renderer { return &Renderer{} }

// Render draws the report on A4 pages with a number at the foot of each one.
func (*Renderer) Render(ctx context.Context, report domain.Report) (document domain.Document, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			document, err = domain.Document{}, errors.New("the PDF could not be made")
		}
	}()
	glyphs, err := newGlyphs()
	if err != nil {
		return domain.Document{}, err
	}
	d := &drawing{ctx: ctx, glyphs: glyphs}
	if err := d.start(); err != nil {
		return domain.Document{}, err
	}
	if err := d.report(report); err != nil {
		return domain.Document{}, err
	}
	if err := d.numbers(); err != nil {
		return domain.Document{}, err
	}
	content, err := d.pdf.GetBytesPdfReturnErr()
	if err != nil {
		return domain.Document{}, fmt.Errorf("write the PDF: %w", err)
	}
	return domain.Document{Content: content, Pages: d.pdf.GetNumberOfPages()}, nil
}

// glyphs tells which characters the fonts have. The Go fonts have Latin, Greek and Cyrillic.
type glyphs struct{ font *sfnt.Font }

func newGlyphs() (glyphs, error) {
	font, err := sfnt.Parse(goregular.TTF)
	if err != nil {
		return glyphs{}, fmt.Errorf("read the font: %w", err)
	}
	return glyphs{font: font}, nil
}

// clean keeps what can be drawn: tabs become spaces, line breaks stay and the characters that the
// font does not have are dropped.
func (g glyphs) clean(text string) string {
	var buffer sfnt.Buffer
	var out strings.Builder
	for _, char := range strings.ReplaceAll(text, "\r\n", "\n") {
		switch {
		case char == '\t':
			out.WriteString(tabWidth)
		case char == '\n' || char == ' ':
			out.WriteRune(char)
		case char < ' ' || char == 0x7f:
		default:
			if index, err := g.font.GlyphIndex(&buffer, char); err == nil && index != 0 {
				out.WriteRune(char)
			}
		}
	}
	return out.String()
}

type drawing struct {
	ctx    context.Context
	glyphs glyphs
	pdf    gopdf.GoPdf
	y      float64
	// header is the row to draw again at the top of a new page, while a table is being drawn.
	header []string
	widths []float64
}

func (d *drawing) start() error {
	d.pdf.Start(gopdf.Config{PageSize: *gopdf.PageSizeA4})
	if err := d.pdf.AddTTFFontData(regular, goregular.TTF); err != nil {
		return fmt.Errorf("load the font: %w", err)
	}
	if err := d.pdf.AddTTFFontData(bold, gobold.TTF); err != nil {
		return fmt.Errorf("load the font: %w", err)
	}
	d.page()
	return nil
}

func (d *drawing) page() {
	d.pdf.AddPage()
	d.y = margin
}

func (d *drawing) font(name string, size float64) error {
	return d.pdf.SetFont(name, "", size)
}

// lines wraps the text by words, and by characters when a word is wider than the line.
func (d *drawing) lines(text string, width float64) ([]string, error) {
	text = d.glyphs.clean(text)
	if text == "" {
		return nil, nil
	}
	lines, err := d.pdf.SplitTextWithWordWrap(text, width)
	if err != nil {
		return nil, fmt.Errorf("wrap the text: %w", err)
	}
	return lines, nil
}

// room makes sure that height fits in the page, and starts another one if it does not.
func (d *drawing) room(height float64) {
	if d.y+height > bodyBottom {
		d.page()
		d.again()
	}
}

func (d *drawing) report(report domain.Report) error {
	if err := d.block(report.Title, bold, titleSize, spaceAfter*1.5); err != nil {
		return err
	}
	for _, section := range report.Sections {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		if section.Heading != "" {
			// A heading is not left alone at the foot of a page.
			if err := d.block(section.Heading, bold, headingSize, spaceAfter/2, textSize*leading*2); err != nil {
				return err
			}
		}
		for _, paragraph := range section.Paragraphs {
			if err := d.ctx.Err(); err != nil {
				return err
			}
			if err := d.block(paragraph, regular, textSize, spaceAfter); err != nil {
				return err
			}
		}
		if section.Table != nil {
			if err := d.table(*section.Table); err != nil {
				return err
			}
		}
	}
	return nil
}

// block writes wrapped text line by line, so that it goes on in the next page when needed.
func (d *drawing) block(text, face string, size, after float64, keep ...float64) error {
	if err := d.font(face, size); err != nil {
		return err
	}
	lines, err := d.lines(text, contentSize)
	if err != nil {
		return err
	}
	height := size * leading
	for i, line := range lines {
		need := height
		if i == 0 && len(keep) > 0 {
			need += keep[0]
		}
		d.room(need)
		d.pdf.SetXY(margin, d.y)
		if err := d.pdf.Cell(nil, line); err != nil {
			return fmt.Errorf("write the text: %w", err)
		}
		d.y += height
	}
	d.y += after
	return nil
}

// again draws the header of the table that goes on in a new page.
func (d *drawing) again() {
	if d.header != nil {
		header := d.header
		d.header = nil // the header of the header is not drawn
		// A header that cannot be drawn is an error of the first row too; it is reported there.
		_ = d.row(header, true)
		d.header = header
	}
}

func (d *drawing) table(table domain.Table) error {
	width := contentSize / float64(len(table.Columns))
	d.widths = make([]float64, len(table.Columns))
	for i := range d.widths {
		d.widths[i] = width
	}
	if err := d.row(table.Columns, true); err != nil {
		return err
	}
	d.header = table.Columns
	defer func() { d.header = nil }()
	for _, cells := range table.Rows {
		if err := d.ctx.Err(); err != nil {
			return err
		}
		if err := d.row(cells, false); err != nil {
			return err
		}
	}
	d.y += spaceAfter
	return nil
}

// row draws a row of the table. A row that fits in a page is never cut between two; a taller one
// goes on in the next page, with the header drawn again.
func (d *drawing) row(cells []string, header bool) error {
	face := regular
	if header {
		face = bold
	}
	if err := d.font(face, cellSize); err != nil {
		return err
	}
	wrapped := make([][]string, len(cells))
	most := 1
	for i, cell := range cells {
		lines, err := d.lines(cell, d.widths[i]-2*padding)
		if err != nil {
			return err
		}
		wrapped[i] = lines
		most = max(most, len(lines))
	}
	height := cellSize * leading
	if whole := float64(most)*height + 2*padding; d.y+whole > bodyBottom && whole <= bodyBottom-margin {
		d.page()
		d.again()
		if err := d.font(face, cellSize); err != nil {
			return err
		}
	}
	for done := 0; done < most; {
		fit := int((bodyBottom - d.y - 2*padding) / height)
		if fit < 1 {
			d.page()
			d.again()
			if err := d.font(face, cellSize); err != nil {
				return err
			}
			continue
		}
		count := min(fit, most-done)
		if err := d.slice(wrapped, done, count, header); err != nil {
			return err
		}
		done += count
	}
	return nil
}

// slice draws count lines of each cell, from the line first, in a box.
func (d *drawing) slice(wrapped [][]string, first, count int, header bool) error {
	height := cellSize * leading
	boxHeight := float64(count)*height + 2*padding
	x := margin
	for i, lines := range wrapped {
		if header {
			d.pdf.SetFillColor(228, 228, 228)
			d.pdf.RectFromUpperLeftWithStyle(x, d.y, d.widths[i], boxHeight, "FD")
			d.pdf.SetFillColor(0, 0, 0)
		} else {
			d.pdf.RectFromUpperLeftWithStyle(x, d.y, d.widths[i], boxHeight, "D")
		}
		for n := first; n < first+count && n < len(lines); n++ {
			d.pdf.SetXY(x+padding, d.y+padding+float64(n-first)*height)
			if err := d.pdf.Cell(nil, lines[n]); err != nil {
				return fmt.Errorf("write the text: %w", err)
			}
		}
		x += d.widths[i]
	}
	d.y += boxHeight
	return nil
}

// numbers writes "n / total" at the foot of every page, once the pages are known.
func (d *drawing) numbers() error {
	total := d.pdf.GetNumberOfPages()
	for page := 1; page <= total; page++ {
		if err := d.pdf.SetPage(page); err != nil {
			return fmt.Errorf("number the pages: %w", err)
		}
		if err := d.font(regular, footerSize); err != nil {
			return err
		}
		text := fmt.Sprintf("%d / %d", page, total)
		width, err := d.pdf.MeasureTextWidth(text)
		if err != nil {
			return fmt.Errorf("number the pages: %w", err)
		}
		d.pdf.SetXY((pageWidth-width)/2, pageHeight-footer)
		if err := d.pdf.Cell(nil, text); err != nil {
			return fmt.Errorf("number the pages: %w", err)
		}
	}
	return nil
}
