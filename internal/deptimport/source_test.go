package deptimport

import (
	"context"
	"github.com/DATA-DOG/go-sqlmock"
	"testing"
)

func TestPreparationFiltersDisabledAndDeduplicates(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := &SQLSource{DB: db, CenterDeptID: "center"}
	mock.ExpectQuery(`SELECT COALESCE.*FROM sys_org WHERE id=`).WithArgs(CorpID).WillReturnRows(sqlmock.NewRows([]string{"ename"}).AddRow("医院"))
	mock.ExpectQuery(`(?s)FROM hos_goods_info WHERE hos_id=\? AND`).WithArgs(CorpID, int64(1), "p", int64(2), "p", int64(3), "p").WillReturnRows(sqlmock.NewRows([]string{"id", "spd_id", "prov_id", "goods_name", "pur_mode", "flag"}).AddRow("g-1", 1, "p", "启用产品", "20", "1").AddRow("g-2", 2, "p", "停用产品", "10", "0"))
	p, e := source.Prepare(context.Background(), []Selection{{SPDID: "1", SupplierID: "p"}, {SPDID: "0001", SupplierID: "p"}, {SPDID: "2", SupplierID: "p"}, {SPDID: "3", SupplierID: "p"}})
	if e != nil {
		t.Fatal(e)
	}
	if len(p.Goods) != 1 || p.Goods[0].ID != "g-1" || p.Disabled != 1 || p.Missing != 1 {
		t.Fatalf("未正确过滤或去重: %#v", p)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
func TestLayoutUsesRealShelfTypeAndExcludesAreas(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := &SQLSource{DB: db}
	mock.ExpectQuery(`SELECT id,COALESCE\(stoc_name.*FROM stoc_info`).WithArgs(CorpID, "d1").WillReturnRows(sqlmock.NewRows([]string{"id", "stoc_name", "is_exclusive"}).AddRow("stoc-1", "库房", 0))
	mock.ExpectQuery(`(?s)sh.kind=20 AND sh.shelf_type IN \('1','3'\).*ORDER BY st.id,COALESCE\(sh.ordinal`).WithArgs(CorpID, "d1").WillReturnRows(sqlmock.NewRows([]string{"id", "prov_id", "shelf_code", "shelf_type"}).AddRow("normal-first", "stoc-1", "normal", 1).AddRow("high-first", "stoc-1", "high", 3))
	layout, e := source.Layout(context.Background(), "d1")
	if e != nil || len(layout.Shelves) != 2 || layout.Shelves[1].Type != 3 {
		t.Fatalf("货位关联错误: %v", e)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}
