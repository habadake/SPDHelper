// Package xlsx writes a minimal OOXML workbook without converting identifiers to numbers.
package xlsx

import (
	"archive/zip"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

func Write(w io.Writer, columns []string, rows [][]string) error {
	return WritePaged(w, columns, len(rows), max(1, len(rows)), 0, func(start, size int) ([][]string, error) {
		return rows[start : start+size], nil
	})
}

// WritePaged sizes columns from the first batch and streams subsequent batches
// directly into the ZIP. Each sheet reserves one Excel row for column headers.
func WritePaged(w io.Writer, columns []string, total, batch, frozenColumns int, load func(start, size int) ([][]string, error)) error {
	return writePaged(w, columns, total, batch, frozenColumns, load, nil)
}

func writePaged(w io.Writer, columns []string, total, batch, frozenColumns int, load func(start, size int) ([][]string, error), print *printTable) error {
	const capacity = 1048575
	if batch <= 0 || total < 0 {
		return fmt.Errorf("invalid worksheet size")
	}
	sheets := max(1, (total+capacity-1)/capacity)
	var types, names, rels, titles strings.Builder
	for i := 1; i <= sheets; i++ {
		fmt.Fprintf(&types, `<Override PartName="/xl/worksheets/sheet%d.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.worksheet+xml"/>`, i)
		name := "物资数据"
		if print != nil {
			name = print.name
		}
		if sheets > 1 {
			name += strconv.Itoa(i)
		}
		fmt.Fprintf(&names, `<sheet name="%s" sheetId="%d" r:id="rId%d"/>`, name, i, i)
		fmt.Fprintf(&rels, `<Relationship Id="rId%d" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet%d.xml"/>`, i, i)
		if print != nil {
			fmt.Fprintf(&titles, `<definedName name="_xlnm.Print_Titles" localSheetId="%d">'%s'!$1:$1</definedName>`, i-1, name)
		}
	}
	workbookViews, printTitles := "", ""
	if print != nil {
		workbookViews = `<bookViews><workbookView/></bookViews>`
		printTitles = "<definedNames>" + titles.String() + "</definedNames>"
	}
	z := zip.NewWriter(w)
	parts := []struct{ name, body string }{
		{"[Content_Types].xml", `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>` + types.String() + `<Override PartName="/xl/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.styles+xml"/></Types>`},
		{"_rels/.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="xl/workbook.xml"/></Relationships>`},
		{"xl/workbook.xml", `<?xml version="1.0" encoding="UTF-8"?><workbook xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` + workbookViews + `<sheets>` + names.String() + `</sheets>` + printTitles + `</workbook>`},
		{"xl/_rels/workbook.xml.rels", `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` + rels.String() + `<Relationship Id="styles" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`},
		{"xl/styles.xml", `<?xml version="1.0" encoding="UTF-8"?><styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><numFmts count="1"><numFmt numFmtId="164" formatCode="0.##########"/></numFmts><fonts count="2"><font><sz val="11"/><name val="Microsoft YaHei"/></font><font><b/><sz val="11"/><color rgb="FFFFFFFF"/><name val="Microsoft YaHei"/></font></fonts><fills count="3"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill><fill><patternFill patternType="solid"><fgColor rgb="FF1976D2"/><bgColor indexed="64"/></patternFill></fill></fills><borders count="1"><border/></borders><cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs><cellXfs count="3"><xf numFmtId="0" fontId="0" fillId="0" borderId="0" xfId="0"/><xf numFmtId="0" fontId="1" fillId="2" borderId="0" xfId="0" applyFill="1" applyFont="1"/><xf numFmtId="164" fontId="0" fillId="0" borderId="0" xfId="0" applyNumberFormat="1"/></cellXfs><cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles></styleSheet>`},
	}
	if print != nil {
		parts[len(parts)-1].body = printTableStyles
	}
	for _, part := range parts {
		entry, e := z.Create(part.name)
		if e != nil {
			return e
		}
		if _, e = io.WriteString(entry, part.body); e != nil {
			return e
		}
	}
	for sheet := 0; sheet < sheets; sheet++ {
		start := sheet * capacity
		if err := writeSheet(z, sheet+1, columns, start, min(total-start, capacity), batch, frozenColumns, load, print); err != nil {
			return err
		}
	}
	return z.Close()
}

func writeSheet(z *zip.Writer, sheet int, columns []string, start, count, batch, frozenColumns int, load func(int, int) ([][]string, error), print *printTable) error {
	entry, e := z.Create(fmt.Sprintf("xl/worksheets/sheet%d.xml", sheet))
	if e != nil {
		return e
	}
	write := func(s string) {
		if e == nil {
			_, e = io.WriteString(entry, s)
		}
	}
	rows, e := load(start, min(count, batch))
	if e != nil {
		return e
	}
	last := columnName(len(columns)) + strconv.Itoa(count+1)
	pane := `<pane ySplit="1" topLeftCell="A2" activePane="bottomLeft" state="frozen"/>`
	if frozenColumns > 0 && frozenColumns < len(columns) {
		pane = fmt.Sprintf(`<pane xSplit="%d" ySplit="1" topLeftCell="%s2" activePane="bottomRight" state="frozen"/>`, frozenColumns, columnName(frozenColumns+1))
	}
	sheetProperties := ""
	if print != nil {
		sheetProperties = `<sheetPr><pageSetUpPr fitToPage="1"/></sheetPr>`
	}
	write(`<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">` + sheetProperties + `<dimension ref="A1:` + last + `"/><sheetViews><sheetView workbookViewId="0">` + pane + `</sheetView></sheetViews><cols>`)
	numeric := make([]bool, len(columns))
	for i, col := range columns {
		if print != nil {
			numeric[i] = print.numeric[i]
			write(fmt.Sprintf(`<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, print.widths[i]))
			continue
		}
		switch col {
		case "单价", "省平台价格", "数量", "金额", "总金额":
			numeric[i] = true
		}
		width := displayWidth(col) + 5
		for _, row := range rows {
			if i < len(row) {
				n := displayWidth(row[i]) + 3
				if n > width {
					width = n
				}
			}
		}
		if width < 12 {
			width = 12
		}
		if width > 60 {
			width = 60
		}
		write(fmt.Sprintf(`<col min="%d" max="%d" width="%d" customWidth="1"/>`, i+1, i+1, width))
	}
	write(`</cols><sheetData>`)
	writeRow := func(index int, values []string, header bool) {
		write(fmt.Sprintf(`<row r="%d">`, index))
		for i, v := range values {
			ref := columnName(i+1) + strconv.Itoa(index)
			style := "0"
			if header {
				style = "1"
			}
			if !header && i < len(numeric) && numeric[i] {
				if number, err := strconv.ParseFloat(v, 64); err == nil && !math.IsNaN(number) && !math.IsInf(number, 0) {
					write(`<c r="` + ref + `" s="2"><v>` + strconv.FormatFloat(number, 'g', -1, 64) + `</v></c>`)
					continue
				}
			}
			write(`<c r="` + ref + `" s="` + style + `" t="inlineStr"><is><t xml:space="preserve">`)
			if e == nil {
				e = xml.EscapeText(entry, []byte(cleanXML(v)))
			}
			write(`</t></is></c>`)
		}
		write(`</row>`)
	}
	writeRow(1, columns, true)
	for i := 0; i < count; {
		size := min(batch, count-i)
		if i > 0 {
			rows, e = load(start+i, size)
			if e != nil {
				return e
			}
		}
		if len(rows) != size {
			return fmt.Errorf("incomplete worksheet batch")
		}
		for _, row := range rows {
			writeRow(i+2, row, false)
			if e != nil {
				return e
			}
			i++
		}
	}
	write(`</sheetData>`)
	if print != nil {
		write(print.pageSetup)
	} else {
		write(`<autoFilter ref="A1:` + last + `"/>`)
	}
	write(`</worksheet>`)
	return e
}
func columnName(n int) string {
	value := ""
	for n > 0 {
		n--
		value = string(rune('A'+n%26)) + value
		n /= 26
	}
	return value
}
func displayWidth(v string) int {
	max, line := 0, 0
	for _, r := range v {
		if r == '\n' {
			if line > max {
				max = line
			}
			line = 0
		} else if r > 127 {
			line += 2
		} else {
			line++
		}
	}
	if line > max {
		max = line
	}
	return max
}
func cleanXML(v string) string {
	return strings.Map(func(r rune) rune {
		if r == 9 || r == 10 || r == 13 || (r >= 0x20 && r <= 0xd7ff) || (r >= 0xe000 && r <= 0xfffd) || (r >= 0x10000 && r <= 0x10ffff) {
			return r
		}
		return -1
	}, v)
}
