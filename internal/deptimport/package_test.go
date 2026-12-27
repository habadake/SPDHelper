package deptimport

import (
	"context"
	"encoding/json"
	"github.com/DATA-DOG/go-sqlmock"
	"reflect"
	"testing"
)

func TestChoosePackage(t *testing.T) {
	small := PackageDefinition{ID: "small", Flag: 2}
	middle := PackageDefinition{ID: "middle", Flag: 1}
	large := PackageDefinition{ID: "large", Flag: 1}
	disabled := PackageDefinition{ID: "disabled", Flag: 0}
	for _, tc := range []struct {
		defs  []PackageDefinition
		size  string
		allow bool
		want  string
	}{
		{[]PackageDefinition{disabled, small}, "max", false, "small"},
		{[]PackageDefinition{small, middle, large}, "min", true, "middle"},
		{[]PackageDefinition{small, middle}, "min", true, "small"},
		{[]PackageDefinition{small, middle}, "min", false, "middle"},
		{[]PackageDefinition{small, middle, large}, "max", true, "large"},
		{[]PackageDefinition{disabled}, "min", true, ""},
		{[]PackageDefinition{small, {ID: "other", Flag: 2}}, "max", false, ""},
	} {
		got, ok := choosePackage(tc.defs, PackageOptions{Size: tc.size, AllowNonStock: tc.allow})
		if got.ID != tc.want || ok != (tc.want != "") {
			t.Fatalf("选择错误: %+v -> %+v", tc, got)
		}
	}
}

type packageAPI struct {
	payload any
	calls   int
}

func (a *packageAPI) Do(_ context.Context, path string, payload any) (map[string]json.RawMessage, error) {
	a.calls++
	a.payload = payload
	return map[string]json.RawMessage{"code": json.RawMessage("0")}, nil
}
func TestPackageUsesDatabaseAndOneProductAllDepartments(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := &SQLSource{DB: db}
	api := &packageAPI{}
	mock.ExpectQuery(`SELECT ID, BRANCH_GOODS_ID, EFF_FLAG.*ORDER BY QTY, ID`).WithArgs("g1", CorpID).WillReturnRows(sqlmock.NewRows([]string{"id", "branch_goods_id", "eff_flag"}).AddRow("pkg1", "branch1", 1).AddRow("pkg2", "branch1", 2))
	mock.ExpectQuery(`(?s)SELECT DISTINCT d.dept_id.*d.flag='1'.*d.dept_id<>\?.*d.pkg_def_id IS NULL`).WithArgs("g1", CorpID, "center").WillReturnRows(sqlmock.NewRows([]string{"dept_id"}).AddRow("d1").AddRow("d2"))
	result := configurePackage(context.Background(), source, api, Good{ID: "g1", SPDID: "1"}, "center", PackageOptions{Size: "max", AllowNonStock: true, ConsumeMode: 20})
	want := Record{"deptIds": []string{"d1", "d2"}, "consumeMode": 20, "pkgQtyDef": "pkg2", "branchGoodsId": "branch1"}
	if result.Status != "success" || result.Departments != 2 || api.calls != 1 || !reflect.DeepEqual(api.payload, want) {
		t.Fatalf("设置错误: %+v %+v", result, api.payload)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	mock.ExpectQuery(`SELECT ID, BRANCH_GOODS_ID, EFF_FLAG`).WithArgs("g2", CorpID).WillReturnRows(sqlmock.NewRows([]string{"id", "branch_goods_id", "eff_flag"}))
	result = configurePackage(context.Background(), source, api, Good{ID: "g2"}, "center", PackageOptions{Size: "min", ConsumeMode: 10})
	if result.Message != "请先设置院区单元包" || api.calls != 1 {
		t.Fatal("没有定义时应跳过")
	}
}
