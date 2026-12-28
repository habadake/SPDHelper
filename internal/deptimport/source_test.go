package deptimport

import (
	"context"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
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

func TestRecheckUsesFullProductIDsAndCurrentPurMode(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := &SQLSource{DB: db}
	goods := []Good{
		{ID: "g-1", SPDID: "1", SupplierID: "p", PurMode: "10"},
		{ID: "g-2", SPDID: "2", SupplierID: "p", PurMode: "10"},
		{ID: "g-3", SPDID: "3", SupplierID: "p", PurMode: "10"},
	}
	mock.ExpectQuery(`WHERE hos_id=\? AND flag='1' AND id IN \(\?,\?,\?\)`).
		WithArgs(CorpID, "g-1", "g-2", "g-3").
		WillReturnRows(sqlmock.NewRows([]string{"id", "prov_id", "pur_mode"}).
			AddRow("g-1", "p", "20").
			AddRow("g-3", "new-supplier", "10"))
	active, err := source.Recheck(context.Background(), goods)
	if err != nil || len(active) != 1 || active[0].SPDID != "1" || active[0].PurMode != "20" {
		t.Fatalf("执行前产品校验结果错误: %v, %v", active, err)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMaintenanceReadsBothTablesOnceForAllSelectedDepartments(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	source := &SQLSource{DB: db}
	mock.ExpectQuery(`FROM dept_goods_info WHERE hos_id=\? AND dept_id IN \(\?,\?\) AND goods_id IN \(\?,\?\)`).
		WithArgs(CorpID, "d1", "d2", "g-1", "g-2").
		WillReturnRows(sqlmock.NewRows([]string{"dept_id", "goods_id", "flag", "target_dept_id"}).
			AddRow("d1", "g-1", "1", "center").
			AddRow("d2", "g-1", "0", ""))
	mock.ExpectQuery(`(?s)JOIN stoc_shelf_goods_info.*st.dept_id IN \(\?,\?\).*b.goods_id IN \(\?,\?\) OR st.is_exclusive=1`).
		WithArgs(CorpID, "d1", "d2", "g-1", "g-2").
		WillReturnRows(sqlmock.NewRows([]string{"dept_id", "goods_id", "shelf_id"}).
			AddRow("d1", "g-1", "d1-normal").
			AddRow("d2", "g-2", "d2-high").
			AddRow("d2", "g-other", "d2-normal"))
	state, err := source.Maintenance(context.Background(), []string{"d1", "d2"}, []Good{{ID: "g-1"}, {ID: "g-2"}})
	if err != nil {
		t.Fatal(err)
	}
	if state["d1"].Goods["g-1"].Flag != "1" || !state["d1"].Shelved["g-1"] || state["d1"].Shelved["g-2"] ||
		state["d2"].Goods["g-1"].Flag != "0" || state["d2"].Shelved["g-1"] || !state["d2"].Shelved["g-2"] ||
		state["d2"].Shelved["g-other"] || !state["d2"].Occupied["d2-normal"] {
		t.Fatalf("未正确按科室隔离产品及货位: %#v", state)
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
