package materials

import (
	"context"
	"database/sql/driver"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
)

func queryColumns() []string { return append(append([]string(nil), Columns...), "__supplier_id") }

func TestSourcePredicatesAndSnapshotSingleQuery(t *testing.T) {
	f, e := ParseFilter(url.Values{"enabled": {"yes"}, "purchasable": {"yes"}, "temporary": {"no"}, "name": {"导管"}, "certificate": {"证001"}, "volume": {"no"}})
	if e != nil {
		t.Fatal(e)
	}
	query, args := sourceQuery(f)
	for _, part := range []string{"FROM hos_goods_info hgi WHERE hgi.goods_name LIKE ?", "hgi.flag = '1'", "hgi.can_purchase = '1'", "hgi.temp_purchase IS NULL OR hgi.temp_purchase <> '1'", "NOT EXISTS (SELECT 1 FROM hos_contract_item_list", "INNER join (", "WHERE pgi.certificate_code LIKE ?"} {
		if !strings.Contains(query, part) {
			t.Fatalf("缺少来源条件 %s", part)
		}
	}
	if strings.Contains(query, "final_result") {
		t.Fatal("仍在结果表筛选")
	}
	if len(args) != 2 || args[0] != "%导管%" || args[1] != "%证001%" {
		t.Fatal("来源条件参数顺序错误")
	}
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	service := &Service{DB: db, QueryTimeout: time.Second, ExportTimeout: time.Second, MaxExportRows: 1}
	values := make([]driver.Value, 27)
	values[0] = "42"
	values[26] = "prov-001"
	mock.ExpectBegin()
	mock.ExpectQuery(`(?s)^select.*ORDER BY 1, 2, 18$`).WithArgs("%导管%", "%证001%").WillReturnRows(sqlmock.NewRows(queryColumns()).AddRow(values...).AddRow(values...))
	mock.ExpectCommit()
	result, e := service.Snapshot(context.Background(), f)
	if e != nil {
		t.Fatal(e)
	}
	if result.Total != 2 || len(result.Rows) != 2 || len(result.Rows[0]) != 26 || len(result.SupplierIDs) != 2 || result.SupplierIDs[0] != "prov-001" || result.FetchedAt.IsZero() {
		t.Fatal("快照缺失全量行或供应商ID")
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	if _, e = ParseFilter(url.Values{"enabled": {"yes"}, "stopped": {"yes"}}); e == nil {
		t.Fatal("接受了冲突状态")
	}
}
