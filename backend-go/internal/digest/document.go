package digest

import (
	"errors"
	"io"
	"strings"

	"github.com/signintech/gopdf"
)

// A4 in points.
const pageWidth, pageHeight = 595.28, 841.89

// The names of the fonts mark them as subsets, which is all of them the file has.
const (
	regular = "GEOPUL+NotoSans-Regular"
	bold    = "GEOPUL+NotoSans-SemiBold"
)

type color struct{ red, green, blue uint8 }

// document draws on the pages of a PDF. Lengths are in points, from the top left; the y of a text is its baseline. The first error is returned by write.
type document struct {
	pdf gopdf.GoPdf
	err error
}

func newDocument(regularFont, boldFont []byte) (*document, error) {
	d := &document{}
	d.pdf.Start(gopdf.Config{PageSize: gopdf.Rect{W: pageWidth, H: pageHeight}})
	// Characters the font does not have, such as Chinese ones, are shown as a box.
	missing := gopdf.TtfOption{OnGlyphNotFoundSubstitute: func(rune) rune { return '\u25a1' }}
	return d, errors.Join(d.pdf.AddTTFFontDataWithOption(regular, regularFont, missing), d.pdf.AddTTFFontDataWithOption(bold, boldFont, missing))
}

func (d *document) addPage() { d.pdf.AddPage() }

func (d *document) write(w io.Writer) error {
	if d.err != nil {
		return d.err
	}
	_, err := d.pdf.WriteTo(w)
	return err
}

func (d *document) check(err error) {
	if d.err == nil {
		d.err = err
	}
}

// box is filled, with round corners when radius is not 0.
func (d *document) box(x, y, width, height, radius float64, c color) {
	d.pdf.SetFillColor(c.red, c.green, c.blue)
	radius = min(radius, width/2, height/2)
	points := 0
	if radius > 0 {
		points = 8
	}
	d.check(d.pdf.Rectangle(x, y, x+width, y+height, "F", radius, points))
}

func (d *document) line(x1, y1, x2, y2, width float64, c color) {
	d.pdf.SetStrokeColor(c.red, c.green, c.blue)
	d.pdf.SetLineWidth(width)
	d.pdf.Line(x1, y1, x2, y2)
}

// icon is a circle with white lines around its middle.
func (d *document) icon(x, y, radius float64, c color, lines [][4]float64) {
	d.box(x-radius, y-radius, 2*radius, 2*radius, radius, c)
	for _, l := range lines {
		d.line(x+l[0], y+l[1], x+l[2], y+l[3], 1, white)
	}
}

func (d *document) text(text string, x, y, size float64, font string, c color) {
	d.check(d.pdf.SetFont(font, "", size))
	d.pdf.SetTextColor(c.red, c.green, c.blue)
	d.pdf.SetXY(x, y)
	if text = oneLine(text); text != "" {
		d.check(d.pdf.Text(text))
	}
}

func (d *document) textRight(text string, x, y, size float64, font string, c color) {
	d.text(text, x-d.width(text, size, font), y, size, font, c)
}

func (d *document) textCenter(text string, x, y, size float64, font string, c color) {
	d.text(text, x-d.width(text, size, font)/2, y, size, font, c)
}

func (d *document) width(text string, size float64, font string) float64 {
	d.check(d.pdf.SetFont(font, "", size))
	width, err := d.pdf.MeasureTextWidth(oneLine(text))
	d.check(err)
	return width
}

var oneLine = strings.NewReplacer("\n", " ", "\r", " ").Replace

// image draws a JPEG file.
func (d *document) image(file []byte, x, y, width, height float64) {
	holder, err := gopdf.ImageHolderByBytes(file)
	if err == nil {
		err = d.pdf.ImageByHolder(holder, x, y, &gopdf.Rect{W: width, H: height})
	}
	d.check(err)
}
