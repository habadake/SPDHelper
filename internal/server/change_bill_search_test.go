package server

import (
	"context"
	"database/sql/driver"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestSearchChangeBills(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	query := map[string]any{
		"keyword": " 0.5%_ ", "id": "B", "fillName": "张",
		"status": "20", "maintainStatus": "60",
		"sFillDate": "2026-12-01", "eFillDate": "2026-12-28",
	}
	args := []driver.Value{"H", "H", "0.5%_", "0.5%_", "0.5%_", "B", "张", "20", "60", "2026-12-01", "2026-12-28"}
	match := ` FROM hos_goods_chg_main m WHERE m.hos_id=\? AND EXISTS .*SUBSTRING_INDEX\(s.hos_goods_id.* OR LOCATE\(\?,g.goods_name\)>0 OR LOCATE\(\?,g.goods_gg\)>0.*m.fill_date<DATE_ADD`
	mock.ExpectQuery(`SELECT COUNT\(\*\)` + match).WithArgs(args...).
		WillReturnRows(sqlmock.NewRows([]string{"total"}).AddRow(21))
	mock.ExpectQuery("SELECT m.id,.*" + match + `.*ORDER BY m.fill_date DESC,m.id DESC LIMIT \? OFFSET \?`).
		WithArgs(append(args, 20, 20)...).
		WillReturnRows(sqlmock.NewRows([]string{"id", "version", "kind", "status", "date", "maker", "reviewer", "review", "expired"}).
			AddRow("B123", 7, 60, 20, "2026-12-28 23:59:59", "张三", nil, nil, nil))
	page, err := searchChangeBills(context.Background(), db, "H", query, 2, 20)
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 21 || len(page.Data) != 1 {
		t.Fatal(page)
	}
	for key, want := range map[string]string{"id": "B123", "version": "7", "maintainStatus": "60", "status": "20", "fillName": "张三", "expiredDate": ""} {
		if got, ok := page.Data[0][key]; !ok || got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}
