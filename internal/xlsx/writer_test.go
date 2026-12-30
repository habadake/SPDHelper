package xlsx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

func workbookParts(t *testing.T, cols []string, rows [][]string) map[string]string {
	t.Helper()
	var buffer bytes.Buffer
	if e := Write(&buffer, cols, rows); e != nil {
		t.Fatal(e)
	}
	return readWorkbookParts(t, &buffer)
}

func readWorkbookParts(t *testing.T, buffer *bytes.Buffer) map[string]string {
	t.Helper()
	archive, e := zip.NewReader(bytes.NewReader(buffer.Bytes()), int64(buffer.Len()))
	if e != nil {
		t.Fatal(e)
	}
	parts := map[string]string{}
	for _, file := range archive.File {
		r, e := file.Open()
		if e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(r)
		r.Close()
		if e != nil {
			t.Fatal(e)
		}
		parts[file.Name] = string(raw)
		decoder := xml.NewDecoder(bytes.NewReader(raw))
		for {
			_, e = decoder.Token()
			if e == io.EOF {
				break
			}
			if e != nil {
				t.Fatalf("%s XML 无效: %v", file.Name, e)
			}
		}
	}
	return parts
}

func TestInventoryPrintLayout(t *testing.T) {
	var workbook bytes.Buffer
	rows := [][]string{{"001", "无菌纱布", "5cm", "厂家", "供应商", "1", ""}}
	date := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	if err := WriteInventory(&workbook, rows, date); err != nil {
		t.Fatal(err)
	}
	parts := readWorkbookParts(t, &workbook)
	for part, expected := range map[string][]string{
		"xl/workbook.xml": {`<definedName name="_xlnm.Print_Titles" localSheetId="0">'盘点表'!$1:$1</definedName>`},
		"xl/styles.xml":   {`numFmtId="0"`, `wrapText="1"`},
		"xl/worksheets/sheet1.xml": {
			`<pageSetUpPr fitToPage="1"/>`,
			`paperSize="9" orientation="portrait" fitToWidth="1" fitToHeight="0"`,
			`&amp;L盘点人签名：__________&amp;R打印时间：2026-01-02`,
			`&amp;C第 &amp;P 页 / 共 &amp;N 页`,
			`r="A2" s="0" t="inlineStr"><is><t xml:space="preserve">001</t>`,
			`r="F2" s="2"><v>1</v>`,
			`r="G2" s="0" t="inlineStr"><is><t xml:space="preserve"></t>`,
		},
	} {
		for _, value := range expected {
			if !strings.Contains(parts[part], value) {
				t.Errorf("%s 缺少 %s", part, value)
			}
		}
	}
}

func TestWorkbookTextSafetyAndStructure(t *testing.T) {
	cols := []string{"物资ID", "HIS编码", "名称", "单价"}
	rows := [][]string{{"42", "00123456789012345678901234567", "=HYPERLINK(\"bad\")", "12.50"}, {"43", "0001", "证<&\x01特殊", "0"}}
	parts := workbookParts(t, cols, rows)
	sheet := parts["xl/worksheets/sheet1.xml"]
	if len(parts) != 6 || !strings.Contains(sheet, `ref="A1:D3"`) || !strings.Contains(sheet, `state="frozen"`) {
		t.Fatal("工作簿结构或冻结表头缺失")
	}
	if strings.Contains(sheet, "<f>") || !strings.Contains(sheet, `t="inlineStr"`) || !strings.Contains(sheet, "00123456789012345678901234567") {
		t.Fatal("编码丢失或文本被解释为公式")
	}
	if !strings.Contains(sheet, `<v>12.5</v>`) || strings.Contains(sheet, "\x01") || !strings.Contains(sheet, "&lt;&amp;") {
		t.Fatal("价格或特殊字符处理错误")
	}
}

func TestConsumptionSummaryNumericColumns(t *testing.T) {
	cols := []string{"产品ID", "单价", "数量", "总金额", "注册证号", "医保编码(27位)"}
	rows := [][]string{{"00002", "12.50", "-2", "-25.00", "0003", "001234567890123456789012345"}}
	sheet := workbookParts(t, cols, rows)["xl/worksheets/sheet1.xml"]
	for _, cell := range []string{
		`r="B2" s="2"><v>12.5</v>`, `r="C2" s="2"><v>-2</v>`, `r="D2" s="2"><v>-25</v>`,
		`r="F2" s="0" t="inlineStr"><is><t xml:space="preserve">001234567890123456789012345</t>`,
	} {
		if !strings.Contains(sheet, cell) {
			t.Error(cell)
		}
	}
}

func TestLogisticsNumericColumns(t *testing.T) {
	cols := []string{"单号", "金额", "产品 ID", "数量", "单价"}
	rows := [][]string{
		{"00012", "25.000000", "00042", "2.00", "12.5000"},
		{"00013", "-6.250000", "00042", "-0.50", "12.5000"},
		{"00014", "0.00", "00043", "0", "0"},
		{"00015", "", "", "", ""},
	}
	sheet := workbookParts(t, cols, rows)["xl/worksheets/sheet1.xml"]
	for ref, value := range map[string]string{
		"B2": "25", "D2": "2", "E2": "12.5",
		"B3": "-6.25", "D3": "-0.5", "B4": "0", "D4": "0",
	} {
		if !strings.Contains(sheet, `<c r="`+ref+`" s="2"><v>`+value+`</v></c>`) {
			t.Errorf("%s 未写入数值 %s", ref, value)
		}
	}
	for ref, value := range map[string]string{"A2": "00012", "C2": "00042", "B5": "", "D5": ""} {
		if !strings.Contains(sheet, `<c r="`+ref+`" s="0" t="inlineStr"><is><t xml:space="preserve">`+value+`</t>`) {
			t.Errorf("%s 未保留原文本 %q", ref, value)
		}
	}
}
