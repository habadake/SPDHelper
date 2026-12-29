package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
)

func TestSummaryFilters(t *testing.T) {
	f := summaryFilter{
		Start: "2024-02-11", End: "2024-02-29", Departments: []string{"d1", "d2"},
		Goods: " 针' ", Mode: "20", Supplier: "p'1", Manufacturer: " 厂家 ", Charging: "0", Volume: "1",
	}
	q, args, err := f.query()
	want := []any{"2024-02-11", "2024-03-01", "d1", "d2", "%针'%", "%针'%", "%针'%", f.Supplier, "%厂家%", "0"}
	if err != nil || !reflect.DeepEqual(args, want) || strings.Count(q, "?") != len(args) || strings.Contains(q, f.Supplier) {
		t.Fatal(err, args, q)
	}
	normalizedQuery := strings.Join(strings.Fields(q), " ")
	for _, part := range []string{
		"t.out_date >= ? AND t.out_date < ?", "COALESCE(sui.operation_room, su.operation_room, t.out_dept_id) IN (?,?)",
		"g.goods_name LIKE ? OR g.goods_gg LIKE ?", "t.pur_mode IN (20,25)", "t.prov_id = ?",
		"g.hos_mfrs_name LIKE ?", "g.charging = ?", "t.normal_contract_id IS NOT NULL",
		"MAX(icd_code), MAX(platform_code), MAX(his_code)", "g.hit_code AS platform_code, g.erp_code AS his_code",
		"HAVING SUM(amount) <> 0", "ORDER BY dept ASC, CAST(goods_id AS UNSIGNED) ASC",
	} {
		if !strings.Contains(normalizedQuery, part) {
			t.Error("missing", part)
		}
	}
	_, group, _ := strings.Cut(q, "GROUP BY")
	group, _, _ = strings.Cut(group, "HAVING")
	if strings.Join(strings.Fields(group), " ") != "dept, goods_id, unit, price, mode_name, charging, second_kind, third_kind, supplier, certificate, volume, kind18, kind18_content, finance_classify" {
		t.Fatal("unexpected grouping", group)
	}
	for _, mode := range []string{"16", "60"} {
		q, args, err = (summaryFilter{Start: f.Start, End: f.Start, Mode: mode, Volume: "0"}).query()
		if err != nil || !strings.Contains(q, "AND t.normal_contract_id IS NULL") || !reflect.DeepEqual(args, []any{f.Start, "2024-02-12", mode}) {
			t.Fatal(err, args, q)
		}
	}
	for _, bad := range []summaryFilter{
		{Start: "2026-02-29", End: f.End}, {Start: f.End, End: f.Start},
		{Start: f.Start, End: f.End, Mode: "10"}, {Start: f.Start, End: f.End, Charging: "2"}, {Start: f.Start, End: f.End, Volume: "yes"},
	} {
		if _, _, err := bad.query(); err == nil {
			t.Errorf("invalid filter accepted: %+v", bad)
		}
	}
}

func TestSummaryRowTypes(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(strings.Fields("dept id name spec unit price qty amount mode charging second third supplier certificate icd platform his mfr kind content volume finance")).
		AddRow("一科", "0002", "针", nil, "支", "12.50", "-2.00", "-25.00", "单元包", "否", nil, nil, "供方", "注册证", "001234567890123456789012345", "000123", "000456", "厂家", "否", nil, "是", nil))
	rows, err := readConsumptionSummary(t.Context(), db, "SELECT", nil)
	if err != nil || len(rows) != 1 {
		t.Fatal(err, rows)
	}
	b, err := json.Marshal(rows[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"goods_id":"0002"`, `"price":12.5`, `"qty":-2`, `"amount":-25`,
		`"icd_code":"001234567890123456789012345"`, `"platform_code":"000123"`, `"his_code":"000456"`, `"manufacturer":"厂家"`} {
		if !strings.Contains(string(b), field) {
			t.Error(field, string(b))
		}
	}
}

func TestSummaryRequiresSession(t *testing.T) {
	handler := New(config.Config{}, nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/reports/consumption-summary", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatal(w.Code)
	}
}
