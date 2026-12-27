package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestStockReportQueryAndColumns(t *testing.T) {
	f := stockFilter{Start: "2026-12-26", End: "2026-12-27", Goods: "123'", Supplier: "supplier", Manufacturer: "厂", Departments: []string{"dept1", "dept2"}}
	for _, direction := range []string{"in", "out"} {
		q, args, err := f.query(direction)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(q, "?") != len(args) || args[1] != "2026-12-28" || strings.Contains(q, f.Goods) {
			t.Fatalf("invalid parameterized query: %v", args)
		}
		for _, part := range []string{"s." + direction + "_stock_type=10", "s." + direction + "_stock_type=20", "SUM(COALESCE(u.qty,b.qty))", "SEPARATOR '，'", "l.batch_code,l.expdt_end_date", "s.in_dept_id IN (?,?)"} {
			if !strings.Contains(q, part) {
				t.Errorf("%s query missing %s", direction, part)
			}
		}
		keys, cols := stockColumns(direction)
		if len(keys) != len(cols) {
			t.Fatal("field labels do not match")
		}
		expected := []string{"单号", "类型", "记账时间", "入库科室"}
		if direction == "out" {
			expected = []string{"单号", "类型", "记账时间", "出库科室", "目标科室"}
		}
		expected = append(expected, "耗材ID", "名称", "规格", "厂家", "供应商", "物资类型", "数量", "唯一码", "单价", "单位", "总金额", "制单人", "审核人", "状态", "批号", "效期", "注册证号", "医保编码")
		if !reflect.DeepEqual(cols, expected) {
			t.Fatal(cols)
		}
	}
	if _, _, err := f.query("invalid"); err == nil {
		t.Fatal("invalid direction accepted")
	}
}

func TestReportProgressSessionIsolation(t *testing.T) {
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	first, err := store.Create(&spd.Session{Username: "first", Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Create(&spd.Session{Username: "second", Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	s := &Server{Store: store}
	r := httptest.NewRequest("POST", "/export", nil)
	r.Header.Set("X-Report-Progress", "export-id")
	p := s.startReportProgress(r, first, 800)
	p.update(500)
	read := func(id string) string {
		req := httptest.NewRequest("GET", "/progress/export-id", nil)
		req.SetPathValue("id", "export-id")
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		s.reportExportProgress(w, req)
		if w.Code != 200 {
			t.Fatal(w.Code)
		}
		return w.Body.String()
	}
	if got := read(first); !strings.Contains(got, `"completed":500`) || !strings.Contains(got, `"total":800`) {
		t.Fatal(got)
	}
	if got := read(second); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
	p.close()
	if got := read(first); !strings.Contains(got, `"total":0`) {
		t.Fatal(got)
	}
}

func TestStockIndexPagesAcrossAccountingDays(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	q, args, err := (stockFilter{Start: "2026-12-25", End: "2026-12-27"}).query("out")
	if err != nil {
		t.Fatal(err)
	}
	mock.ExpectQuery(`SELECT day,COUNT\(\*\).*GROUP BY day ORDER BY day DESC`).WithArgs("2026-12-25", "2026-12-28", "h00a2").WillReturnRows(sqlmock.NewRows([]string{"day", "count"}).AddRow("2026-12-27", 2).AddRow("2026-12-25", 3))
	idx, err := buildStockIndex(context.Background(), db, q, args)
	if err != nil || idx.Total != 5 {
		t.Fatal(idx, err)
	}
	columns := []string{"bill", "qty", "epc"}
	mock.ExpectQuery(`SELECT .*ORDER BY account_date DESC.*LIMIT \? OFFSET \?`).WithArgs("2026-12-27", "2026-12-28", "h00a2", 1, 1).WillReturnRows(sqlmock.NewRows(columns).AddRow("A", "2", "E01，E02"))
	mock.ExpectQuery(`SELECT .*ORDER BY account_date DESC.*LIMIT \? OFFSET \?`).WithArgs("2026-12-25", "2026-12-26", "h00a2", 2, 0).WillReturnRows(sqlmock.NewRows(columns).AddRow("B", "1", nil).AddRow("C", "3", nil))
	rows, err := idx.page(context.Background(), db, "out", 1, 3)
	if err != nil || len(rows) != 3 || rows[0]["bill"] != "A" || rows[2]["bill"] != "C" {
		t.Fatal(rows, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
