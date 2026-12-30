package xlsx

import (
	"io"
	"time"
)

type printTable struct {
	name      string
	widths    []int
	numeric   map[int]bool
	pageSetup string
}

// WriteInventory writes an inventory count sheet with space for handwritten counts.
func WriteInventory(w io.Writer, rows [][]string, date time.Time) error {
	columns := []string{"物资ID", "名称", "规格", "厂家", "供应商", "库存数量", "盘点数量"}
	print := printTable{
		name:    "盘点表",
		widths:  []int{12, 19, 15, 19, 19, 12, 12},
		numeric: map[int]bool{5: true, 6: true},
		pageSetup: `<pageMargins left="0.25" right="0.25" top="0.55" bottom="0.55" header="0.25" footer="0.25"/>` +
			`<pageSetup paperSize="9" orientation="portrait" fitToWidth="1" fitToHeight="0"/>` +
			`<headerFooter scaleWithDoc="0"><oddHeader>&amp;L盘点人签名：__________&amp;R打印时间：` + date.Format("2006-01-02") +
			`</oddHeader><oddFooter>&amp;C第 &amp;P 页 / 共 &amp;N 页</oddFooter></headerFooter>`,
	}
	return writePaged(w, columns, len(rows), max(1, len(rows)), 0, func(start, size int) ([][]string, error) {
		return rows[start : start+size], nil
	}, &print)
}

const printTableStyles = `<?xml version="1.0" encoding="UTF-8"?>
<styleSheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main">
  <fonts count="2">
    <font><sz val="11"/><name val="Microsoft YaHei"/></font>
    <font><b/><sz val="11"/><name val="Microsoft YaHei"/></font>
  </fonts>
  <fills count="2"><fill><patternFill patternType="none"/></fill><fill><patternFill patternType="gray125"/></fill></fills>
  <borders count="2">
    <border/>
    <border><left style="thin"/><right style="thin"/><top style="thin"/><bottom style="thin"/></border>
  </borders>
  <cellStyleXfs count="1"><xf numFmtId="0" fontId="0" fillId="0" borderId="0"/></cellStyleXfs>
  <cellXfs count="3">
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment vertical="center" wrapText="1"/></xf>
    <xf numFmtId="0" fontId="1" fillId="0" borderId="1" xfId="0" applyFont="1" applyBorder="1" applyAlignment="1"><alignment horizontal="center" vertical="center" wrapText="1"/></xf>
    <xf numFmtId="0" fontId="0" fillId="0" borderId="1" xfId="0" applyBorder="1" applyAlignment="1"><alignment horizontal="right" vertical="center" wrapText="1"/></xf>
  </cellXfs>
  <cellStyles count="1"><cellStyle name="Normal" xfId="0" builtinId="0"/></cellStyles>
</styleSheet>`
