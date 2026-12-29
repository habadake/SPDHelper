package server

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
)

func TestLogisticsFilters(t *testing.T) {
	f := logisticsFilter{Start: "2024-02-29", End: "2024-02-29", Supplier: "p'1"}
	q, args, err := f.query()
	if err != nil || strings.Count(q, "UNION ALL") != 3 || strings.Count(q, "sb.prov_id = ?") != 4 ||
		strings.Count(q, "-sb.qty * sb.in_price") != 2 || !strings.HasSuffix(q, "ORDER BY audit_date DESC, id DESC, goods_id") {
		t.Fatal(q, err)
	}
	if len(args) != 12 || strings.Contains(q, f.Supplier) {
		t.Fatal(args)
	}
	if strings.Count(q, "LEFT JOIN lmm_dept_buy_main req ON s.out_stock_kind = 20 AND req.id = s.source_bill_id") != 1 ||
		strings.Count(q, "COALESCE(req.fillter,'') AS receiver") != 1 {
		t.Fatal(q)
	}
	for i := 0; i < len(args); i += 3 {
		if !reflect.DeepEqual(args[i:i+3], []any{f.Start, "2024-03-01", f.Supplier}) {
			t.Fatal(args)
		}
	}
	for _, kind := range []string{"1", "2"} {
		f.Kind = kind
		q, _, err = f.query()
		if err != nil || strings.Count(q, "UNION ALL") != 1 || strings.Contains(q, "退还入库") != (kind == "2") || strings.Contains(q, "退货出库") != (kind == "1") {
			t.Fatal(q, err)
		}
	}
	f.Departments = []string{"d1", "d2"}
	f.Bill = " 12 "
	f.Goods = "["
	f.StockKind = "-21"
	q, args, err = f.query()
	if err != nil || strings.Contains(q, "UNION ALL") || strings.Contains(q, "lmm_dept_buy_main") ||
		!strings.Contains(q, "s.in_dept_id IN (?,?)") || !strings.Contains(q, "s.status IN (20,30,60)") ||
		!reflect.DeepEqual(args, []any{f.Start, "2024-03-01", "21", "d1", "d2", f.Supplier, "%12%", "%[%", "%[%", "%[%"}) {
		t.Fatal(q, args, err)
	}
	f.StockKind = "40"
	if q, _, err = f.query(); err != nil || q != "" {
		t.Fatal("退还入库不适用科室筛选", q, err)
	}
	for _, invalid := range []logisticsFilter{
		{Start: "2026-02-29", End: "2026-03-01"},
		{Start: "2026-10-02", End: "2026-10-01"},
		{Start: f.Start, End: f.End, Kind: "0"},
		{Start: f.Start, End: f.End, StockKind: "21"},
	} {
		if _, _, err = invalid.query(); err == nil {
			t.Fatalf("accepted invalid filter %+v", invalid)
		}
	}
}

func TestLogisticsRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(strings.Fields("id kind dept receiver date goods name spec unit category supplier qty price amount")).
		AddRow("1", "领用出库", "科室", "申请人", "2026-12-26 23:59:59", "g", "产品", "大", "件", "类别", "供方", "-2.00", "1.2345", "-2.469000").
		AddRow("2", "采购入库", "中心库", "", "2026-12-26 00:00:00", "", "", "", "", "", "", nil, nil, nil))
	rows, err := readLogistics(t.Context(), db, "SELECT", nil)
	if err != nil || len(rows) != 2 || rows[0].Receiver != "申请人" || rows[1].Receiver != "" || rows[0].Qty != "-2.00" || rows[0].Price != "1.2345" || rows[0].Amount != "-2.469000" || rows[1].Price != "" {
		t.Fatal(rows, err)
	}
}

func TestLogisticsRequiresSession(t *testing.T) {
	handler := New(config.Config{}, nil)
	for _, route := range []string{"GET /api/logistics/suppliers", "POST /api/logistics/query", "GET /api/logistics/catalog", "POST /api/logistics/catalog", "GET /api/logistics/catalog/001", "POST /api/logistics/catalog/001"} {
		method, path, _ := strings.Cut(route, " ")
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(method, path, nil))
		if response.Code != http.StatusUnauthorized {
			t.Fatal(route, response.Code)
		}
	}
}
