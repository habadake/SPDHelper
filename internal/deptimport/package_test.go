package deptimport

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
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
func TestPackageUsesDatabaseAndSelectedDepartments(t *testing.T) {
	db, mock, e := sqlmock.New()
	if e != nil {
		t.Fatal(e)
	}
	defer db.Close()
	source := &SQLSource{DB: db}
	api := &packageAPI{}
	mock.ExpectQuery(`SELECT ID, BRANCH_GOODS_ID, EFF_FLAG.*ORDER BY QTY, ID`).WithArgs("g1", CorpID).WillReturnRows(sqlmock.NewRows([]string{"id", "branch_goods_id", "eff_flag"}).AddRow("pkg1", "branch1", 1).AddRow("pkg2", "branch1", 2))
	mock.ExpectQuery(`SELECT DISTINCT d.dept_id.*d.dept_id IN \(\?,\?,\?\).*d.flag='1'.*d.dept_id<>\?.*d.pkg_def_id IS NULL`).WithArgs(CorpID, "d1", "d2", "d3", "g1", "center").WillReturnRows(sqlmock.NewRows([]string{"dept_id"}).AddRow("d1").AddRow("d2"))
	deptIDs := []string{"d1", "d2", "d3"}
	result := configurePackage(context.Background(), source, api, Good{ID: "g1", SPDID: "1"}, deptIDs, "center", PackageOptions{Size: "max", AllowNonStock: true, ConsumeMode: 20})
	want := Record{"deptIds": []string{"d1", "d2"}, "consumeMode": 20, "pkgQtyDef": "pkg2", "branchGoodsId": "branch1"}
	if result.Status != "success" || result.Departments != 2 || api.calls != 1 || !reflect.DeepEqual(api.payload, want) {
		t.Fatalf("设置错误: %+v %+v", result, api.payload)
	}
	if e = mock.ExpectationsWereMet(); e != nil {
		t.Fatal(e)
	}
	mock.ExpectQuery(`SELECT ID, BRANCH_GOODS_ID, EFF_FLAG`).WithArgs("g2", CorpID).WillReturnRows(sqlmock.NewRows([]string{"id", "branch_goods_id", "eff_flag"}))
	result = configurePackage(context.Background(), source, api, Good{ID: "g2"}, deptIDs, "center", PackageOptions{Size: "min", ConsumeMode: 10})
	if result.Message != "请先设置院区单元包" || api.calls != 1 {
		t.Fatal("没有定义时应跳过")
	}
}

func TestImportJobScopesPackageOverwriteToSelectedDepartments(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	upstream := newAPI()
	upstream.depts["d1"][0]["targetDeptId"] = "center"
	upstream.depts["d2"] = []Record{{"goodsId": "g-1", "flag": "1", "targetDeptId": "center", "deptId": "d2"}}
	source := struct {
		*fakeSource
		PackageSource
	}{&fakeSource{api: upstream}, &SQLSource{DB: db}}
	api := &packageAPI{}
	mock.ExpectQuery(`SELECT ID, BRANCH_GOODS_ID, EFF_FLAG`).WithArgs("g-1", CorpID).WillReturnRows(sqlmock.NewRows([]string{"id", "branch_goods_id", "eff_flag"}).AddRow("pkg1", "branch1", 1))
	mock.ExpectQuery(`SELECT DISTINCT d.dept_id.*d.dept_id IN \(\?\).*d.dept_id<>\? ORDER BY d.dept_id`).WithArgs(CorpID, "d1", "g-1", "center").WillReturnRows(sqlmock.NewRows([]string{"dept_id"}).AddRow("d1"))

	manager := New(source)
	job, err := manager.Start("owner", Request{
		RequestID:   "package-overwrite",
		Departments: []string{"d1", "d1"},
		Products:    []Selection{{SPDID: "1", SupplierID: "p"}},
		Package:     PackageOptions{Size: "min", ConsumeMode: 10, Overwrite: true},
	}, api, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	job = waitJob(t, manager, job.ID)
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
	want := Record{"deptIds": []string{"d1"}, "consumeMode": 10, "pkgQtyDef": "pkg1", "branchGoodsId": "branch1"}
	if job.Status != "completed" || len(job.PackageResults) != 1 || job.PackageResults[0].Departments != 1 || api.calls != 1 || !reflect.DeepEqual(api.payload, want) {
		t.Fatalf("单元包任务结果错误: %+v, 请求: %+v", job, api.payload)
	}
}
