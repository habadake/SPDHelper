package deptimport

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
)

type bulkSource struct {
	fakeSource
	preparation Preparation
}

func (s *bulkSource) Prepare(context.Context, []Selection) (Preparation, error) {
	return s.preparation, nil
}

type countingAPI struct {
	*fakeAPI
	importSizes []int
	shelfSizes  map[string][]int
	reads       map[string]int
}

func (a *countingAPI) Do(ctx context.Context, path string, payload any) (map[string]json.RawMessage, error) {
	switch path {
	case importPath:
		a.importSizes = append(a.importSizes, len(payload.(Record)["hosGoodsInfos"].([]Record)))
	case shelfImportPath:
		body := payload.(Record)
		code := text(body["stockShelfVo"].(Record)["shelfCode"])
		a.shelfSizes[code] = append(a.shelfSizes[code], len(body["stockShelfGoods"].([]Record)))
	default:
		a.reads[path]++
	}
	response, err := a.fakeAPI.Do(ctx, path, payload)
	if err == nil && path == shelfGoodsPath {
		var page Record
		if err = decode(response["data"], &page); err != nil {
			return nil, err
		}
		// Simulate a large pending-goods list with every selected product on page one.
		page["total"] = 800
		response["data"] = raw(page)
	}
	return response, err
}

func TestDepartmentSubmitsProductAndShelfSelectionsInBatches(t *testing.T) {
	preparation := Preparation{Target: Department{ID: "center", Name: "SPD运营中心"}, HospitalName: "医院"}
	dtos := map[string]Record{}
	for i := 0; i < 200; i++ {
		id := fmt.Sprintf("bulk-%d", i)
		mode := "10"
		if i >= 120 {
			mode = "20"
		}
		preparation.Goods = append(preparation.Goods, Good{ID: id, SPDID: fmt.Sprint(i + 100), SupplierID: "p", PurMode: mode})
		dtos[id] = Record{"id": id, "flag": "1", "purMode": mode, "isSpecialized": "0"}
	}
	api := &countingAPI{fakeAPI: newAPI(), shelfSizes: map[string][]int{}, reads: map[string]int{}}
	engine := Engine{Source: &bulkSource{fakeSource: fakeSource{api: api.fakeAPI}, preparation: preparation}, API: api}
	dept := Department{ID: "d2", Name: "科室二"}
	ctx := context.Background()
	existing, err := engine.Source.Maintenance(ctx, []string{dept.ID}, preparation.Goods)
	if err != nil {
		t.Fatal(err)
	}
	result := engine.Department(ctx, dept, preparation, existing[dept.ID], dtos, func(string, int) {})
	if result.Status != "success" || result.Imported != 200 || result.Maintained != 200 {
		t.Fatalf("批量导入失败: %+v", result)
	}
	if !reflect.DeepEqual(api.importSizes, []int{50, 50, 50, 50}) || !reflect.DeepEqual(api.shelfSizes["normal-first"], []int{50, 50, 20}) || !reflect.DeepEqual(api.shelfSizes["high-first"], []int{50, 30}) {
		t.Fatalf("提交批次不符合预期: import=%v shelves=%v", api.importSizes, api.shelfSizes)
	}
	// A second run with all goods already imported and correctly shelved needs no writes or pending-goods lookup.
	writes := len(api.writes)
	readCount := api.reads[shelfGoodsPath]
	if readCount != 1 {
		t.Fatalf("待维护列表已找到全部产品，仍读取了 %d 页", readCount)
	}
	api.reads = map[string]int{}
	existing, err = engine.Source.Maintenance(ctx, []string{dept.ID}, preparation.Goods)
	if err != nil {
		t.Fatal(err)
	}
	result = engine.Department(ctx, dept, preparation, existing[dept.ID], map[string]Record{}, func(string, int) {})
	if result.Status != "success" || result.Existing != 200 || result.Maintained != 200 || len(api.writes) != writes || len(api.reads) != 0 {
		t.Fatalf("重复运行仍发起多余请求: %+v", result)
	}
}
