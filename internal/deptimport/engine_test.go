package deptimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeSource struct {
	api              *fakeAPI
	missingHigh      bool
	disableAfter     int
	preparations     int
	maintenanceReads int
}

func (f *fakeSource) Maintenance(ctx context.Context, deptIDs []string, goods []Good) (map[string]DepartmentMaintenance, error) {
	f.maintenanceReads++
	result := map[string]DepartmentMaintenance{}
	for _, deptID := range deptIDs {
		departmentGoods, err := f.DepartmentGoods(ctx, deptID, goods)
		if err != nil {
			return nil, err
		}
		bindings, err := f.ShelfBindings(ctx, deptID, goods)
		if err != nil {
			return nil, err
		}
		state := DepartmentMaintenance{Goods: departmentGoods, Shelved: map[string]bool{}, Occupied: map[string]bool{}}
		for _, binding := range bindings {
			state.Shelved[binding.GoodsID] = true
			state.Occupied[binding.ShelfID] = true
		}
		result[deptID] = state
	}
	return result, nil
}

func (f *fakeSource) DepartmentGoods(_ context.Context, deptID string, goods []Good) (map[string]DepartmentGood, error) {
	f.api.mu.Lock()
	defer f.api.mu.Unlock()
	byID := map[string]DepartmentGood{}
	for _, record := range f.api.depts[deptID] {
		byID[text(record["goodsId"])] = DepartmentGood{Flag: text(record["flag"]), TargetID: text(record["targetDeptId"])}
	}
	result := map[string]DepartmentGood{}
	for _, good := range goods {
		if state, ok := byID[good.ID]; ok {
			result[good.ID] = state
		}
	}
	return result, nil
}
func (f *fakeSource) ShelfBindings(_ context.Context, deptID string, goods []Good) ([]ShelfBinding, error) {
	f.api.mu.Lock()
	defer f.api.mu.Unlock()
	selected := map[string]bool{}
	for _, good := range goods {
		selected[good.ID] = true
	}
	var result []ShelfBinding
	for _, record := range f.api.bindings[deptID] {
		if id := text(record["id"]); selected[id] {
			result = append(result, ShelfBinding{GoodsID: id, ShelfID: deptID + "-" + text(record["shelfCode"])})
		}
	}
	return result, nil
}

func (f *fakeSource) Departments(context.Context) ([]Department, error) {
	return []Department{{ID: "d1", Name: "科室一"}, {ID: "d2", Name: "科室二"}}, nil
}
func (f *fakeSource) Prepare(_ context.Context, selections []Selection) (Preparation, error) {
	f.preparations++
	p := Preparation{Target: Department{ID: "center", Name: "SPD运营中心"}, HospitalName: "医院"}
	for _, selection := range selections {
		switch selection.SPDID {
		case "1":
			p.Goods = append(p.Goods, Good{ID: "g-1", SPDID: "1", SupplierID: "p", PurMode: "10"})
		case "2":
			if f.disableAfter > 0 && f.preparations >= f.disableAfter {
				p.Disabled++
			} else {
				p.Goods = append(p.Goods, Good{ID: "g-2", SPDID: "2", SupplierID: "p", PurMode: "20"})
			}
		case "3":
			p.Disabled++
		}
	}
	return p, nil
}
func (f *fakeSource) Recheck(_ context.Context, goods []Good) ([]Good, error) {
	f.preparations++
	if f.disableAfter == 0 || f.preparations < f.disableAfter {
		return goods, nil
	}
	active := []Good{}
	for _, good := range goods {
		if good.ID != "g-2" {
			active = append(active, good)
		}
	}
	return active, nil
}
func (f *fakeSource) Layout(_ context.Context, id string) (Layout, error) {
	shelves := []Shelf{{ID: id + "-normal-first", WarehouseID: id, Code: "normal-first", Type: 1}, {ID: id + "-normal-second", WarehouseID: id, Code: "normal-second", Type: 1}, {ID: id + "-high-first", WarehouseID: id, Code: "high-first", Type: 3}}
	if f.missingHigh && id == "d2" {
		shelves = shelves[:2]
	}
	return Layout{Warehouses: []Warehouse{{ID: id}}, Shelves: shelves}, nil
}

type fakeAPI struct {
	mu         sync.Mutex
	depts      map[string][]Record
	bindings   map[string][]Record
	imports    []string
	writes     []string
	failImport bool
	wrongShelf bool
}

func newAPI() *fakeAPI {
	return &fakeAPI{depts: map[string][]Record{"d1": {{"id": "dept-existing", "goodsId": "g-1", "flag": "1", "targetDeptId": "other", "deptId": "d1", "price": 123}}, "d2": {}}, bindings: map[string][]Record{"d1": {{"id": "g-1", "ssgiId": "old", "shelfCode": "normal-second"}, {"id": "g-9", "ssgiId": "unrelated", "shelfCode": "normal-second"}}}, wrongShelf: false}
}
func raw(value any) json.RawMessage { b, _ := json.Marshal(value); return b }
func (a *fakeAPI) Do(_ context.Context, path string, payload any) (map[string]json.RawMessage, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	response := func(value any) (map[string]json.RawMessage, error) {
		return map[string]json.RawMessage{"code": raw(0), "data": raw(value)}, nil
	}
	var object Record
	_ = decode(raw(payload), &object)
	paged := func(records []Record) (map[string]json.RawMessage, error) {
		return response(Record{"total": len(records), "data": records})
	}
	switch path {
	case importQueryPath:
		return paged([]Record{{"id": "g-1", "flag": "1", "purMode": "10", "isSpecialized": "0"}, {"id": "g-2", "flag": "1", "purMode": "20", "isSpecialized": "0"}})
	case targetPath:
		return response([]Record{{"stockId": "center", "stocName": "SPD运营中心"}})
	case deptListPath:
		q := object["queryObject"].(map[string]any)
		return paged(a.depts[text(q["deptId"])])
	case shelfListPath:
		id := text(object["provId"])
		return response([]Record{{"id": id + "-normal-first", "provId": id, "shelfCode": "normal-first", "shelfType": 1, "kind": 20}, {"id": id + "-normal-second", "provId": id, "shelfCode": "normal-second", "shelfType": 1, "kind": 20}, {"id": id + "-high-first", "provId": id, "shelfCode": "high-first", "shelfType": 3, "kind": 20}})
	case importPath:
		a.writes = append(a.writes, path)
		a.imports = append(a.imports, text(object["deptId"]))
		if a.failImport {
			return nil, errors.New("network timeout")
		}
		if text(object["targetDeptId4imp"]) != "center" {
			return nil, errors.New("wrong target")
		}
		dept := text(object["deptId"])
		var goods []Record
		decode(raw(object["hosGoodsInfos"]), &goods)
		for _, good := range goods {
			if text(good["id"]) == "g-3" {
				return nil, errors.New("disabled product submitted")
			}
			a.depts[dept] = append(a.depts[dept], Record{"id": "dept-" + dept + text(good["id"]), "goodsId": good["id"], "flag": "1", "targetDeptId": "center", "deptId": dept, "purMode": good["purMode"]})
		}
		return response(nil)
	case modifyTargetPath:
		a.writes = append(a.writes, path)
		var records []Record
		decode(raw(payload), &records)
		for _, record := range records {
			if _, ok := record["price"]; ok {
				return nil, errors.New("original Vue field removal not applied")
			}
			for _, current := range a.depts[text(record["deptId"])] {
				if current["id"] == record["id"] {
					current["targetDeptId"] = record["targetDeptId"]
				}
			}
		}
		return response(nil)
	case shelfGoodsPath:
		q := object["queryObject"].(map[string]any)
		dept := text(q["stocId"])
		records := []Record{}
		for _, record := range a.depts[dept] {
			bound := false
			for _, binding := range a.bindings[dept] {
				if binding["id"] == record["goodsId"] {
					bound = true
				}
			}
			if !bound {
				records = append(records, record)
			}
		}
		return paged(records)
	case shelfImportPath:
		a.writes = append(a.writes, path)
		shelf := object["stockShelfVo"].(map[string]any)
		dept := text(shelf["provId"])
		var records []Record
		decode(raw(object["stockShelfGoods"]), &records)
		for _, record := range records {
			id := text(record["goodsId"])
			if id == "g-2" && text(shelf["shelfType"]) != "3" || id == "g-1" && text(shelf["shelfType"]) != "1" {
				a.wrongShelf = true
			}
			if strings.Contains(text(shelf["id"]), "second") {
				a.wrongShelf = true
			}
			a.bindings[dept] = append(a.bindings[dept], Record{"id": id, "ssgiId": "new-" + dept + id, "shelfCode": shelf["shelfCode"]})
		}
		return response(nil)
	}
	return nil, fmt.Errorf("unexpected API %s", path)
}
func waitJob(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		job, _ := m.Get("owner", id)
		if job.Status == "completed" || job.Status == "failed" {
			return job
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return Job{}
}
func TestSequentialImportAndShelfMaintenance(t *testing.T) {
	api := newAPI()
	source := &fakeSource{api: api}
	manager := New(source)
	request := Request{RequestID: "one", Departments: []string{"d1", "d2"}, Products: []Selection{{SPDID: "1", SupplierID: "p"}, {SPDID: "2", SupplierID: "p"}, {SPDID: "3", SupplierID: "p"}}}
	first, err := manager.Start("owner", request, api, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	duplicate, err := manager.Start("owner", request, api, func(context.Context) error { return nil })
	if err != nil || duplicate.ID != first.ID {
		t.Fatal("重复提交创建了第二个任务")
	}
	job := waitJob(t, manager, first.ID)
	if job.Status != "completed" || job.Completed != 2 || job.Disabled != 1 || job.Percent != 100 {
		t.Fatalf("任务状态错误: %#v", job)
	}
	if source.maintenanceReads != 1 {
		t.Fatalf("任务应一次读取全部科室的已有数据，实际读取 %d 次", source.maintenanceReads)
	}
	for _, result := range job.Results {
		if result.Status != "success" || result.Maintained != 2 {
			t.Fatalf("科室处理失败: %#v", result)
		}
	}
	if job.Results[0].Imported != 1 || job.Results[0].Existing != 1 || job.Results[0].TargetsUpdated != 1 {
		t.Fatal("已有产品未正确跳过导入或更新请购目标")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if api.wrongShelf || len(api.imports) != 2 || api.imports[0] != "d1" || api.imports[1] != "d2" {
		t.Fatal("未按科室顺序或货位类型执行")
	}
	foundOther, foundExisting := false, false
	for _, binding := range api.bindings["d1"] {
		if binding["id"] == "g-9" {
			foundOther = true
		}
		if binding["id"] == "g-1" {
			if foundExisting || binding["shelfCode"] != "normal-second" {
				t.Fatal("已维护产品被重复上架或移动")
			}
			foundExisting = true
		}
	}
	if !foundOther || !foundExisting {
		t.Fatal("影响了原有货位")
	}
	if _, ok := manager.Get("other", first.ID); ok {
		t.Fatal("其他会话可读取任务")
	}
}
func TestMissingShelfDoesNotSubmitDepartmentWrites(t *testing.T) {
	api := newAPI()
	source := &fakeSource{api: api, missingHigh: true}
	manager := New(source)
	job, err := manager.Start("owner", Request{RequestID: "missing", Departments: []string{"d2"}, Products: []Selection{{SPDID: "1", SupplierID: "p"}, {SPDID: "2", SupplierID: "p"}}}, api, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	finished := waitJob(t, manager, job.ID)
	if len(finished.Results) != 1 || finished.Results[0].Status != "failed" {
		t.Fatal("缺失货位未报告失败")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.writes) != 0 {
		t.Fatal("缺少所需货位时仍提交写入")
	}
}

func TestProductDisabledAfterJobPreparationIsSkipped(t *testing.T) {
	api := newAPI()
	source := &fakeSource{api: api, disableAfter: 2}
	manager := New(source)
	job, err := manager.Start("owner", Request{RequestID: "disabled-later", Departments: []string{"d2"}, Products: []Selection{{SPDID: "1", SupplierID: "p"}, {SPDID: "2", SupplierID: "p"}}}, api, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	finished := waitJob(t, manager, job.ID)
	if len(finished.Results) != 1 || finished.Results[0].Status != "success" || finished.Results[0].Skipped != 1 || finished.Results[0].Maintained != 1 {
		t.Fatalf("未重新过滤执行前停用产品: %#v", finished)
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	for _, record := range api.depts["d2"] {
		if record["goodsId"] == "g-2" {
			t.Fatal("导入了执行前停用的产品")
		}
	}
}

func TestAuthenticationFailureStopsBeforeAnyWrite(t *testing.T) {
	api := newAPI()
	source := &fakeSource{api: api}
	manager := New(source)
	job, err := manager.Start("owner", Request{RequestID: "auth", Departments: []string{"d2"}, Products: []Selection{{SPDID: "1", SupplierID: "p"}}}, api, func(context.Context) error { return errors.New("登录失效") })
	if err != nil {
		t.Fatal(err)
	}
	finished := waitJob(t, manager, job.ID)
	if finished.Status != "failed" {
		t.Fatal("登录失效任务未停止")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.writes) != 0 {
		t.Fatal("登录失效后仍写入")
	}
}
func TestUncertainWriteIsNotRetried(t *testing.T) {
	api := newAPI()
	source := &fakeSource{api: api}
	api.failImport = true
	manager := New(source)
	job, err := manager.Start("owner", Request{RequestID: "timeout", Departments: []string{"d2"}, Products: []Selection{{SPDID: "1"}}}, api, func(context.Context) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	finished := waitJob(t, manager, job.ID)
	if !finished.Results[0].NeedsReview || finished.Results[0].Status != "partial" {
		t.Fatal("未标记不确定写入结果")
	}
	api.mu.Lock()
	defer api.mu.Unlock()
	if len(api.writes) != 1 {
		t.Fatal("自动重试了业务写入")
	}
}
