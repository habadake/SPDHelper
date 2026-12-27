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
	return a.fakeAPI.Do(ctx, path, payload)
}

func TestDepartmentSubmitsCompleteProductAndShelfSelections(t *testing.T) {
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
	engine := Engine{Source: &bulkSource{preparation: preparation}, API: api, Check: func(context.Context) error { return nil }}
	dept := Department{ID: "d2", Name: "科室二"}
	result := engine.Department(context.Background(), dept, preparation, dtos, func(string, int) {})
	if result.Status != "success" || result.Imported != 200 || result.Maintained != 200 {
		t.Fatalf("批量导入失败: %+v", result)
	}
	if !reflect.DeepEqual(api.importSizes, []int{200}) || !reflect.DeepEqual(api.shelfSizes["normal-first"], []int{120}) || !reflect.DeepEqual(api.shelfSizes["high-first"], []int{80}) {
		t.Fatalf("未一次提交完整分组: import=%v shelves=%v", api.importSizes, api.shelfSizes)
	}
	// A second run with all goods already imported and correctly shelved needs no writes or pending-goods lookup.
	writes := len(api.writes)
	readCount := api.reads[shelfGoodsPath]
	deptReads := api.reads[deptListPath]
	result = engine.Department(context.Background(), dept, preparation, dtos, func(string, int) {})
	if result.Status != "success" || result.Existing != 200 || result.Maintained != 200 || len(api.writes) != writes || api.reads[shelfGoodsPath] != readCount || api.reads[deptListPath] != deptReads+1 {
		t.Fatalf("重复运行仍发起多余请求: %+v", result)
	}
}
