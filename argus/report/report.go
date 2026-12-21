// Package report prints the measurements as an official-looking A4 document.
package report

import (
	"bytes"
	_ "embed"
	"fmt"
	"strings"
	"time"

	"codeberg.org/go-pdf/fpdf"
)

//go:embed fonts/golos-regular.ttf
var regular []byte

//go:embed fonts/golos-semibold.ttf
var semibold []byte

//go:embed fonts/mono.ttf
var mono []byte

// Row is a label with its value.
type Row struct {
	Label, Value string
	Mono         bool
}

type Column struct {
	Head  string
	Width float64 // share of the page
	Right bool
	Mono  bool
}

type Table struct {
	Columns []Column
	Rows    [][]string
	Bold    func(row, col int) bool
}

type Trace struct{ Caption, Text string }

type Report struct {
	Number, From, To, Made string
	About                  []Row
	Parts                  []Part
	Signed                 string // place and date
	Signature              []byte // PNG
}

// Part is what was measured at one location. When there is only one, it needs no name.
type Part struct {
	Name          string
	About, Method []Row
	Sections      []Section
}

// Section is one numbered table with a note under it, or paths of packets.
type Section struct {
	Title, Note string
	Table       Table
	Empty       string // said when the table has no rows
	Traces      []Trace
}

const (
	margin = 18.0
	width  = 210 - 2*margin
	bottom = 24.0
)

type doc struct {
	*fpdf.Fpdf
	chapter, section int
}

// Write makes the document.
func Write(r Report) ([]byte, error) {
	f := fpdf.New("P", "mm", "A4", "")
	f.AddUTF8FontFromBytes("golos", "", regular)
	f.AddUTF8FontFromBytes("golos", "B", semibold)
	f.AddUTF8FontFromBytes("mono", "", mono)
	f.SetTitle("Извештај "+r.Number, true)
	f.SetCreator("Argus", true)
	made := time.Now().UTC()
	f.SetCreationDate(made)
	f.SetModificationDate(made)
	f.SetMargins(margin, 14, margin)
	f.SetCellMargin(0)
	f.SetAutoPageBreak(true, bottom)
	f.AliasNbPages("{n}")
	d := &doc{Fpdf: f}
	f.SetHeaderFunc(func() { d.header(r.Number) })
	f.SetFooterFunc(func() {
		f.SetY(-17)
		f.SetDrawColor(205, 208, 212)
		f.SetLineWidth(0.2)
		f.Line(margin, f.GetY(), margin+width, f.GetY())
		f.SetY(-15)
		d.font("golos", "", 8, 95)
		f.CellFormat(width/2, 5, "Израђено "+r.Made, "", 0, "L", false, 0, "")
		// {n} becomes the number of pages only at the end, so the line is set as wide as it will be then
		f.CellFormat(width/2+f.GetStringWidth("{n}")-f.GetStringWidth("2"), 5, fmt.Sprintf("Страна %d од {n}", f.PageNo()), "", 0, "R", false, 0, "")
	})
	f.AddPage()

	f.Ln(5)
	d.font("golos", "B", 19, 20)
	f.CellFormat(width, 9, "Извештај", "", 1, "C", false, 0, "")
	d.font("golos", "", 10, 20)
	f.CellFormat(width, 7, "за период од "+r.From+" до "+r.To, "", 1, "C", false, 0, "")
	f.Ln(4)
	d.rows(r.About)
	for i, p := range r.Parts {
		if i > 0 {
			f.AddPage()
		}
		d.write(p, i == len(r.Parts)-1)
	}
	d.sign(r.Signed, r.Signature)
	var out bytes.Buffer
	if err := f.Output(&out); err != nil {
		return nil, err
	}
	return zoned(out.Bytes(), made), nil
}

// zoned marks the times in the document's properties as UTC. Without the mark every reader
// takes them for its own zone. The space before the bracket gives its place to the mark, so
// that the document's table of contents stays right.
func zoned(b []byte, t time.Time) []byte {
	at := "(D:" + t.Format("20060102150405")
	for _, name := range []string{"/CreationDate", "/ModDate"} {
		b = bytes.Replace(b, []byte(name+" "+at+")"), []byte(name+at+"Z)"), 1)
	}
	return b
}

// signHeight is the room the signature needs.
const signHeight = 44.0

func (d *doc) write(r Part, last bool) {
	if r.Name != "" {
		d.chapter, d.section = d.chapter+1, 0
		d.Ln(6)
		d.font("golos", "B", 14, 20)
		d.CellFormat(width, 8, fmt.Sprintf("%d. %s", d.chapter, r.Name), "", 1, "L", false, 0, "")
		d.Ln(2)
		d.rows(r.About)
	}

	d.title("Начин мерења", 20)
	d.rows(r.Method)

	for i, x := range r.Sections {
		if len(x.Traces) > 0 {
			d.title(x.Title, min(traceHeight(x.Traces[0]), 190))
			for _, t := range x.Traces {
				d.trace(t)
			}
			continue
		}
		body := 24.0
		// the last table goes to the next page together with the signature, which must not stand alone
		if h := 20 + float64(len(x.Table.Rows))*10.8 + signHeight; last && i == len(r.Sections)-1 && h < 200 {
			body = h
		}
		d.title(x.Title, body)
		if len(x.Table.Rows) == 0 {
			d.font("golos", "", 10, 20)
			d.MultiCell(width, 5.5, x.Empty, "", "L", false)
		} else {
			d.table(x.Table)
		}
		d.note(x.Note)
	}
}

func (d *doc) font(family, style string, size float64, gray int) {
	d.SetFont(family, style, size)
	d.SetTextColor(gray, gray, gray)
}

// room starts a new page when h does not fit on this one.
func (d *doc) room(h float64) {
	if d.GetY()+h > 297-bottom {
		d.AddPage()
	}
}

func (d *doc) header(number string) {
	const top, h = 13.0, 9.0
	d.SetFillColor(20, 20, 20)
	d.logo(margin, top, h)
	d.SetDrawColor(140, 145, 150)
	d.SetLineWidth(0.25)
	d.Line(margin+10.5, top, margin+10.5, top+h)
	d.font("golos", "B", 14, 20)
	d.SetXY(margin+13.5, top)
	d.CellFormat(60, h, "Argus", "", 0, "L", false, 0, "")
	d.font("golos", "", 9, 95)
	label := "Извештај бр. "
	w := d.GetStringWidth(label)
	d.SetFont("mono", "", 9)
	n := d.GetStringWidth(number)
	d.SetX(margin + width - w - n - 2)
	d.SetFont("golos", "", 9)
	d.CellFormat(w+2, h, label, "", 0, "R", false, 0, "")
	d.font("mono", "", 9, 20)
	d.CellFormat(n, h, number, "", 0, "R", false, 0, "")
	d.SetDrawColor(20, 20, 20)
	d.SetLineWidth(0.5)
	d.Line(margin, top+h+3.5, margin+width, top+h+3.5)
	d.SetLineWidth(0.2)
	d.SetXY(margin, top+h+6)
}

// logo is the Panoptikon mark, from logo.svg.
func (d *doc) logo(x0, y0, h float64) {
	const k = 0.5522847498
	q := h / 679
	x, y := func(v float64) float64 { return x0 + (v-374)*q }, func(v float64) float64 { return y0 + (v-320)*q }
	to := func(a, b, c, e, f, g float64) { d.CurveBezierCubicTo(x(a), y(b), x(c), y(e), x(f), y(g)) }
	d.MoveTo(x(374), y(320))
	d.LineTo(x(699), y(320))
	to(699+184*k, 320, 883, 537-217*k, 883, 537)
	to(883, 537+217*k, 686+197*k, 754, 686, 754)
	d.LineTo(x(526), y(754))
	d.LineTo(x(526), y(882))
	d.LineTo(x(374), y(999))
	d.ClosePath()
	const cx, cy, r = 633.7, 541.0, 81.3
	d.MoveTo(x(cx), y(cy-r))
	to(cx-r*k, cy-r, cx-r, cy-r*k, cx-r, cy)
	to(cx-r, cy+r*k, cx-r*k, cy+r, cx, cy+r)
	to(cx+r*k, cy+r, cx+r, cy+r*k, cx+r, cy)
	to(cx+r, cy-r*k, cx+r*k, cy-r, cx, cy-r)
	d.ClosePath()
	d.DrawPath("F*")
}

// title starts a section; body is how much of it must follow on the same page.
func (d *doc) title(s string, body float64) {
	d.room(15 + body)
	d.section++
	number := fmt.Sprintf("%d.", d.section)
	if d.chapter > 0 {
		number = fmt.Sprintf("%d.%d.", d.chapter, d.section)
	}
	d.Ln(6)
	d.font("golos", "B", 11.5, 20)
	d.CellFormat(width, 7, number+" "+s, "", 1, "L", false, 0, "")
	d.Ln(1.5)
}

func (d *doc) note(s string) {
	if s == "" {
		return
	}
	d.Ln(1.5)
	d.font("golos", "", 8.5, 95)
	d.MultiCell(width, 4.5, s, "", "L", false)
}

func (d *doc) grid() {
	d.SetDrawColor(140, 145, 150)
	d.SetLineWidth(0.2)
	d.SetFillColor(238, 240, 242)
}

func (d *doc) rows(list []Row) {
	d.grid()
	const label, line = 50.0, 5.0
	for _, r := range list {
		face := "golos"
		if r.Mono {
			face = "mono"
		}
		d.font(face, "", 9.5, 20)
		lines := d.SplitText(r.Value, width-label-4)
		h := max(float64(len(lines)), 1)*line + 2.6
		d.room(h)
		x, y := d.GetXY()
		d.Rect(x, y, label, h, "FD")
		d.Rect(x+label, y, width-label, h, "D")
		d.font("golos", "", 9.5, 20)
		d.SetXY(x+1.6, y+1.3)
		d.CellFormat(label, line, r.Label, "", 0, "L", false, 0, "")
		d.SetFont(face, "", 9.5)
		for i, l := range lines {
			d.SetXY(x+label+1.6, y+1.3+float64(i)*line)
			d.CellFormat(width-label-3.2, line, l, "", 0, "L", false, 0, "")
		}
		d.SetXY(margin, y+h)
	}
}

func (d *doc) table(t Table) {
	d.grid()
	total := 0.0
	for _, c := range t.Columns {
		total += c.Width
	}
	const line = 4.2
	size := 8.5
	switch n := len(t.Columns); {
	case n > 10:
		size = 7
	case n > 8:
		size = 8
	}
	draw := func(cells []string, head bool, row int) {
		wrapped, h := make([][]string, len(cells)), line
		for i, s := range cells {
			d.face(t.Columns[i], head, size)
			wrapped[i] = d.SplitText(s, width*t.Columns[i].Width/total-2.4)
			h = max(h, float64(len(wrapped[i]))*line)
		}
		h += 2.4
		x, y := margin, d.GetY()
		for i, c := range t.Columns {
			w := width * c.Width / total
			style := "D"
			if head {
				style = "FD"
			}
			d.Rect(x, y, w, h, style)
			align := "L"
			if c.Right {
				align = "R"
			}
			d.face(c, head, size)
			d.SetTextColor(20, 20, 20)
			// the mono face has no bold here, so a value that matters gets the bold one
			if !head && t.Bold != nil && t.Bold(row, i) {
				d.SetFont("golos", "B", size)
			}
			for k, l := range wrapped[i] {
				d.SetXY(x+1.2, y+1.2+float64(k)*line)
				d.CellFormat(w-2.4, line, l, "", 0, align, false, 0, "")
			}
			x += w
		}
		d.SetXY(margin, y+h)
	}
	heads := make([]string, len(t.Columns))
	for i, c := range t.Columns {
		heads[i] = c.Head
	}
	draw(heads, true, 0)
	for i, r := range t.Rows {
		if d.GetY()+line*2+2.4 > 297-bottom {
			d.AddPage()
			d.grid()
			draw(heads, true, 0)
		}
		draw(r, false, i)
	}
}

func (d *doc) face(c Column, head bool, size float64) {
	if head || !c.Mono {
		d.SetFont("golos", "", size)
	} else {
		d.SetFont("mono", "", size-0.5)
	}
}

const traceLine = 3.7

func traceHeight(t Trace) float64 {
	return float64(strings.Count(t.Text, "\n")+1)*traceLine + 14
}

func (d *doc) trace(t Trace) {
	lines := strings.Split(t.Text, "\n")
	const line = traceLine
	d.room(min(traceHeight(t), 200))
	d.font("golos", "", 9, 20)
	d.CellFormat(width, 6, t.Caption, "", 1, "L", false, 0, "")
	d.SetFillColor(240, 242, 244)
	d.font("mono", "", 7.6, 20)
	d.CellFormat(width, 2, "", "", 1, "L", true, 0, "")
	for _, l := range lines {
		for d.GetStringWidth(l) > width-6 && len([]rune(l)) > 1 {
			r := []rune(l)
			l = string(r[:len(r)-1])
		}
		d.CellFormat(width, line, "  "+l, "", 1, "L", true, 0, "")
	}
	d.CellFormat(width, 2, "", "", 1, "L", true, 0, "")
	d.Ln(3)
}

// sign closes the document. The machine wrote it; the signature says who stands behind it.
func (d *doc) sign(signed string, signature []byte) {
	d.room(signHeight)
	y := d.GetY() + 24
	d.font("golos", "", 8.5, 95)
	d.SetXY(margin, y+14)
	d.CellFormat(width, 5, "Овај извештај је аутоматски генерисан.", "", 0, "C", false, 0, "")
	d.SetDrawColor(20, 20, 20)
	d.SetLineWidth(0.25)
	const w = 68.0
	d.font("golos", "", 9, 20)
	for i, s := range []string{"Место и датум", "Потпис"} {
		x := margin + float64(i)*(width-w)
		d.Line(x, y, x+w, y)
		d.SetXY(x, y+1.5)
		d.CellFormat(w, 5, s, "", 0, "C", false, 0, "")
	}
	d.font("golos", "", 10, 20)
	d.SetXY(margin, y-6)
	d.CellFormat(w, 5, signed, "", 0, "C", false, 0, "")
	if len(signature) == 0 {
		return
	}
	opt := fpdf.ImageOptions{ImageType: "PNG"}
	if i := d.RegisterImageOptionsReader("signature", opt, bytes.NewReader(signature)); i != nil {
		const most, high = 60.0, 21.0
		k := min(most/i.Width(), high/i.Height())
		sw, sh := i.Width()*k, i.Height()*k
		d.ImageOptions("signature", margin+width-w/2-sw/2, y-sh, sw, sh, false, opt, 0, "")
	}
}
