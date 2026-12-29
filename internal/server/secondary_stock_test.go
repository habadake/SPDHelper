package server

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSecondaryStockInventoryRows(t *testing.T) {
	stock := []secondaryStockRow{
		{GoodsID: "004", Supplier: "乙", Qty: "1"},
		{GoodsID: "001", Name: "纱布", Spec: "5cm", Maker: "厂家", Supplier: "甲", Qty: "0.1"},
		{GoodsID: "002", Name: "手套", Qty: "2.50"},
		{GoodsID: "003", Supplier: "乙", Qty: "1"},
		{GoodsID: "001", Supplier: "乙", Qty: "0.2"},
		{GoodsID: "001", Supplier: "甲", Qty: "0.7"},
		{GoodsID: "002", Qty: "-0.25"},
	}
	rows, err := secondaryStockInventoryRows(stock)
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"002", "手套", "", "", "", "2.25", ""},
		{"003", "", "", "", "乙", "1", ""},
		{"004", "", "", "", "乙", "1", ""},
		{"001", "纱布", "5cm", "厂家", "乙、甲", "1", ""},
	}
	if !reflect.DeepEqual(rows, want) {
		t.Fatalf("汇总结果 = %v，期望 %v", rows, want)
	}
}

func TestSecondaryStockEncodesPriceAndAmountAsNumbers(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	columns := []string{"goods_id", "name", "spec", "maker", "department", "qty", "batch", "supplier",
		"price", "amount", "production_date", "expiry", "in_time", "temporary", "volume", "certificate",
		"icd_code", "his_code", "platform_code", "unique_code", "mode", "financial_kind"}
	mock.ExpectQuery("SELECT stock").WillReturnRows(sqlmock.NewRows(columns).
		AddRow("001", "纱布", "5cm", "厂家", "SPD运营中心", "2.00", "001", "供应商",
			[]byte("1.031234"), []byte("2.06246800"), "", "", "2026-12-29 14:03:21", "否", "否", "", "001234", "", "", "", "低值", ""))
	rows, err := readSecondaryStock(t.Context(), db, "SELECT stock", nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{`"price":1.031234`, `"amount":2.06246800`, `"icd_code":"001234"`, `"in_time":"2026-12-29 14:03:21"`} {
		if !strings.Contains(string(payload), expected) {
			t.Errorf("missing %s in %s", expected, payload)
		}
	}
}
