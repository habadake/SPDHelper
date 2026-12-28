package server

import (
	"reflect"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/deptimport"
)

func TestChangeDetailFilter(t *testing.T) {
	q := changeDetailRequest{Kind: "60", Status: "30", Keyword: "a_%", Bill: "CHG01", Start: "2026-12-28", End: "2026-12-28"}
	from, args, err := q.filter()
	want := []any{deptimport.CorpID, "60", "30", "CHG01", "a_%", "a_%", "a_%", q.Start, q.End}
	if err != nil || !reflect.DeepEqual(args, want) || strings.Contains(from, q.Keyword) || !strings.Contains(from, "expired_date<DATE_ADD(?,INTERVAL 1 DAY)") {
		t.Fatalf("%s %v %v", from, args, err)
	}
	for _, end := range []string{"2026-12-27", "2026-02-30"} {
		q.End = end
		if _, _, err := q.filter(); err == nil {
			t.Errorf("accepted %s", end)
		}
	}
}

func TestChangeDetailValues(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("SELECT").WillReturnRows(sqlmock.NewRows(changeDetailColumns).AddRow("CHG01", "001", "产品", "规格", "010", "020", "盒", "1.50", "30", "118", "1", "9", nil, nil, nil, nil, nil, nil, nil))
	rows, err := db.Query("SELECT")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if !rows.Next() {
		t.Fatal("missing row")
	}
	d := changeDictionary{"118": {"1": "护理材料"}, "kind": {"118": "商品子类"}, "status": {"30": "生效"}}
	row, err := d.scan(rows)
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{"status": "生效", "kind": "商品子类", "before": "护理材料", "after": "9", "his": "010", "goods": "001", "effective": ""} {
		if row[key] != want {
			t.Errorf("%s = %q, want %q", key, row[key], want)
		}
	}
}
