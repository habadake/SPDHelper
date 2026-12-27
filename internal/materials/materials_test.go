package materials

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func TestFilterValidationAndParameters(t *testing.T) {
	f, e := ParseFilter(url.Values{"spd_id": {"00042"}, "name": {"A%_!"}, "specification": {"0.5mm"}, "manufacturer": {"maker' OR 1=1 --"}, "certificate": {"证001"}, "tender_code": {"00123"}, "supplier_id": {"prov-001"}, "volume": {"yes"}, "temporary": {"no"}, "purchasable": {"yes"}, "stopped": {"yes"}})
	if e != nil {
		t.Fatal(e)
	}
	clause, args := sourceQuery(f)
	if strings.Contains(clause, "OR 1=1") || !strings.Contains(clause, "ESCAPE '!'") {
		t.Fatal("值拼接进 SQL 或通配符未转义")
	}
	want := []any{int64(42), "%A!%!_!!%", "%0.5mm%", "%maker' OR 1=1 --%", "%00123%", "prov-001", "%证001%"}
	if f.SupplierID != "prov-001" {
		t.Fatal("供应商ID未解析")
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("筛选参数不一致: %#v", args)
	}
	for _, q := range []url.Values{{"spd_id": {"1 OR 1=1"}}, {"spd_id": {"-1"}}, {"spd_id": {"9223372036854775808"}}, {"page": {"0"}}, {"page_size": {"10000"}}, {"volume": {"true"}}, {"name": {strings.Repeat("a", 501)}}, {"supplier": {"旧名称"}}, {"supplier_id": {strings.Repeat("a", 129)}}} {
		if _, e := ParseFilter(q); e == nil {
			t.Errorf("无效参数被接受: %v", q)
		}
	}
	for _, value := range []string{"yes", "no"} {
		query, _ := sourceQuery(Filter{Stopped: value})
		want := "hgi.flag IS NULL OR hgi.flag <> '1'"
		if value == "no" {
			want = "hgi.flag = '1'"
		}
		if !strings.Contains(query, want) {
			t.Fatal("停用与启用筛选未正确取反")
		}
	}
}

func TestSupplierIDFiltersSearchAndExportAtGoodsTable(t *testing.T) {
	for _, export := range []bool{false, true} {
		t.Run(strconv.FormatBool(export), func(t *testing.T) {
			db, mock, e := sqlmock.New()
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			service := &Service{DB: db, QueryTimeout: time.Second, ExportTimeout: time.Second, MaxExportRows: 100}
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT COUNT\(\*\).*WHERE hgi.goods_name LIKE \?.*hgi.prov_id = \?`).WithArgs("%导管%", "prov-001").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(1))
			values := make([]driver.Value, len(queryColumns()))
			values[0] = "42"
			values[15] = "同名供应商"
			expectation := mock.ExpectQuery(`(?s)hgi.prov_id = \?.*ORDER BY 1, 2, 18`)
			if export {
				expectation.WithArgs("%导管%", "prov-001")
			} else {
				expectation.WithArgs("%导管%", "prov-001", 20, int64(0))
			}
			expectation.WillReturnRows(sqlmock.NewRows(queryColumns()).AddRow(values...))
			mock.ExpectCommit()
			filter := Filter{SupplierID: "prov-001", Name: "导管", Page: 1, PageSize: 20}
			var result Result
			if export {
				result, e = service.Export(context.Background(), filter)
			} else {
				result, e = service.Search(context.Background(), filter)
			}
			if e != nil || result.Total != 1 || len(result.Columns) != 26 {
				t.Fatalf("供应商ID过滤失败: %v", e)
			}
			if e = mock.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
		})
	}
}

func TestSuppliersAreLoadedFromCollectorWithIDs(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	service := &Service{DB: db, QueryTimeout: time.Second}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT DISTINCT hc.prov_id.*FROM hos_collector hc.*bas_company_info bci ON bci.id = hc.prov_id`).WillReturnRows(sqlmock.NewRows([]string{"prov_id", "cname"}).AddRow("prov-001", "同名供方").AddRow("prov-002", "同名供方"))
	mock.ExpectCommit()
	suppliers, e := service.Suppliers(context.Background())
	if e != nil {
		t.Fatal(e)
	}
	if len(suppliers) != 2 || suppliers[0].ID == suppliers[1].ID || suppliers[0].Name != "同名供方" {
		t.Fatal("同名供应商未按独立ID保留")
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}

func TestSearchSnapshotPaginationAndNulls(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	s := &Service{DB: db, QueryTimeout: time.Second, ExportTimeout: time.Second, MaxExportRows: 100}
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)SELECT COUNT\(\*\).*hgi.goods_name`).WithArgs("%导管%").WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(41))
	values := make([]driver.Value, len(queryColumns()))
	values[0] = "123"
	values[1] = "0001234567890123456789"
	values[7] = "导管"
	mock.ExpectQuery(`(?s)ORDER BY 1, 2, 18 LIMIT \? OFFSET \?`).WithArgs("%导管%", 20, int64(20)).WillReturnRows(sqlmock.NewRows(queryColumns()).AddRow(values...))
	mock.ExpectCommit()
	result, e := s.Search(context.Background(), Filter{Name: "导管", Page: 2, PageSize: 20})
	if e != nil {
		t.Fatal(e)
	}
	if result.Total != 41 || result.Page != 2 || len(result.Rows) != 1 || result.Rows[0][1] != "0001234567890123456789" || result.Rows[0][25] != "" {
		t.Fatalf("分页或文本/NULL 转换错误: %#v", result)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
}

func TestExportAllMatchingRowsAndLimit(t *testing.T) {
	for _, limit := range []int{1, 100} {
		t.Run(strconv.Itoa(limit), func(t *testing.T) {
			db, mock, e := sqlmock.New()
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			s := &Service{DB: db, QueryTimeout: time.Second, ExportTimeout: time.Second, MaxExportRows: limit}
			mock.ExpectBegin()
			mock.ExpectQuery(`(?s)SELECT COUNT\(\*\)`).WillReturnRows(sqlmock.NewRows([]string{"count"}).AddRow(2))
			if limit == 1 {
				mock.ExpectRollback()
			} else {
				values := make([]driver.Value, len(queryColumns()))
				values[0] = "42"
				mock.ExpectQuery(`(?s)ORDER BY 1, 2, 18$`).WillReturnRows(sqlmock.NewRows(queryColumns()).AddRow(values...).AddRow(values...))
				mock.ExpectCommit()
			}
			result, e := s.Export(context.Background(), Filter{Page: 99, PageSize: 20})
			if limit == 1 {
				if !errors.Is(e, ErrExportLimit) {
					t.Fatalf("未拒绝超限导出: %v", e)
				}
			} else if e != nil || len(result.Rows) != 2 {
				t.Fatalf("未导出全部结果: %v", e)
			}
			if e = mock.ExpectationsWereMet(); e != nil {
				t.Fatal(e)
			}
		})
	}
}
