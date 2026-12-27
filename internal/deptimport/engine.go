package deptimport

import (
	"context"
	"fmt"
	"sort"
)

type DepartmentResult struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Status         string `json:"status"`
	Message        string `json:"message"`
	Imported       int    `json:"imported"`
	Existing       int    `json:"existing"`
	Maintained     int    `json:"maintained"`
	Skipped        int    `json:"skipped"`
	TargetsUpdated int    `json:"targets_updated"`
	NeedsReview    bool   `json:"needs_review"`
}
type Engine struct {
	Source Source
	API    API
	Check  func(context.Context) error
}

func (e *Engine) Department(ctx context.Context, dept Department, p Preparation, dtos map[string]Record, progress func(string, int)) (result DepartmentResult) {
	result = DepartmentResult{ID: dept.ID, Name: dept.Name, Status: "failed"}
	submitted := false
	fail := func(err error) DepartmentResult {
		result.Message = err.Error()
		if submitted {
			result.Status = "partial"
			result.NeedsReview = true
			result.Message += "；已提交部分操作，未自动重试，请核对原站结果"
		}
		return result
	}
	if err := e.Check(ctx); err != nil {
		return fail(err)
	}
	selections := make([]Selection, 0, len(p.Goods))
	for _, good := range p.Goods {
		selections = append(selections, Selection{SPDID: good.SPDID, SupplierID: good.SupplierID})
	}
	fresh, err := e.Source.Prepare(ctx, selections)
	if err != nil {
		return fail(fmt.Errorf("执行前重新核对产品状态失败"))
	}
	if fresh.Target.ID != p.Target.ID {
		return fail(fmt.Errorf("请购目标信息已变化，请重新执行"))
	}
	result.Skipped += fresh.Disabled + fresh.Missing
	p.Goods = fresh.Goods
	if len(p.Goods) == 0 {
		result.Status = "skipped"
		result.Message = "执行前产品已全部停用或失效"
		return result
	}
	for _, good := range p.Goods {
		if dtos[good.ID] == nil || text(dtos[good.ID]["purMode"]) != good.PurMode {
			return fail(fmt.Errorf("产品属性已变化，请刷新产品后重新执行"))
		}
	}
	progress("核对请购目标与已有产品", 5)
	targets, err := array(ctx, e.API, targetPath, Record{"id": dept.ID, "hosId": CorpID})
	if err != nil {
		return fail(err)
	}
	targetAllowed := false
	for _, target := range targets {
		if text(target["stockId"]) == p.Target.ID {
			targetAllowed = true
		}
	}
	if !targetAllowed {
		return fail(fmt.Errorf("该科室未配置请购目标 SPD运营中心，请先在原站配置科室请购关系"))
	}
	existing, err := list(ctx, e.API, deptListPath, Record{"hosId": CorpID, "deptId": dept.ID, "flag": ""})
	if err != nil {
		return fail(err)
	}
	byGoods := map[string]Record{}
	for _, record := range existing {
		id := text(record["goodsId"])
		if byGoods[id] != nil {
			return fail(fmt.Errorf("科室存在重复产品记录 %s，请先核对", id))
		}
		byGoods[id] = record
	}
	wanted := map[string]Good{}
	for _, good := range p.Goods {
		if record := byGoods[good.ID]; record != nil && text(record["flag"]) != "1" {
			result.Skipped++
			continue
		}
		wanted[good.ID] = good
	}
	if len(wanted) == 0 {
		result.Status = "skipped"
		result.Message = "所选产品在该科室均已停用，不自动恢复"
		return result
	}
	layout, err := e.Source.Layout(ctx, dept.ID)
	if err != nil {
		return fail(fmt.Errorf("读取科室库房或货位失败"))
	}
	desired := map[int]Shelf{}
	for _, shelf := range layout.Shelves {
		if _, ok := desired[shelf.Type]; !ok {
			desired[shelf.Type] = shelf
		}
	}
	neededTypes := map[int]bool{}
	for _, good := range wanted {
		typ := 1
		if good.PurMode == "20" {
			typ = 3
		}
		neededTypes[typ] = true
	}
	for typ := range desired {
		if !neededTypes[typ] {
			delete(desired, typ)
		}
	}
	for _, good := range wanted {
		typ := 1
		if good.PurMode == "20" {
			typ = 3
		}
		if desired[typ].ID == "" {
			return fail(fmt.Errorf("科室缺少类型 %d 的有效货位（1普通/3高值），未提交导入", typ))
		}
	}
	shelfDTOs := map[string]Record{}
	bindings := map[string][]Record{}
	for _, warehouse := range layout.Warehouses {
		shelves, err := array(ctx, e.API, shelfListPath, Record{"hosId": CorpID, "provId": warehouse.ID})
		if err != nil {
			return fail(err)
		}
		for _, shelf := range shelves {
			shelfDTOs[text(shelf["id"])] = shelf
		}
		records, err := list(ctx, e.API, shelfExistingPath, Record{"hosId": CorpID, "provId": warehouse.ID, "shelfCodeIds": []string{}})
		if err != nil {
			return fail(err)
		}
		bindings[warehouse.ID] = records
	}
	for typ, shelf := range desired {
		required := 0
		for _, good := range wanted {
			goodType := 1
			if good.PurMode == "20" {
				goodType = 3
			}
			if goodType == typ {
				required++
			}
		}
		if required == 0 {
			continue
		}
		dto := shelfDTOs[shelf.ID]
		if dto == nil || text(dto["kind"]) != "20" || text(dto["shelfType"]) != fmt.Sprint(typ) || text(dto["provId"]) != shelf.WarehouseID || text(dto["shelfCode"]) != shelf.Code {
			return fail(fmt.Errorf("货位状态已变化，请重新执行"))
		}
		for _, warehouse := range layout.Warehouses {
			if warehouse.ID == shelf.WarehouseID && warehouse.Exclusive {
				if required > 1 {
					return fail(fmt.Errorf("专属库房货位只能绑定一种产品，未提交导入"))
				}
				for _, record := range bindings[warehouse.ID] {
					if text(record["shelfCode"]) == shelf.Code {
						if _, ok := wanted[text(record["id"])]; !ok {
							return fail(fmt.Errorf("专属货位已绑定其他产品，未提交导入"))
						}
					}
				}
			}
		}
	}
	progress("导入科室产品", 20)
	groups := map[string][]Record{}
	for _, good := range p.Goods {
		if _, ok := wanted[good.ID]; !ok {
			continue
		}
		if byGoods[good.ID] != nil {
			result.Existing++
			continue
		}
		dto := dtos[good.ID]
		if dto == nil {
			return fail(fmt.Errorf("产品候选数据不完整"))
		}
		key := text(dto["isSpecialized"])
		groups[key] = append(groups[key], dto)
	}
	groupKeys := []string{}
	for key := range groups {
		groupKeys = append(groupKeys, key)
	}
	sort.Strings(groupKeys)
	for _, key := range groupKeys {
		err = submitSelection(groups[key], func(batch []Record) error {
			submitted = true
			_, err := call(ctx, e.API, importPath, Record{"hosId": CorpID, "hosName": p.HospitalName, "deptId": dept.ID, "deptName": dept.Name, "hosGoodsInfos": batch, "targetDeptId4imp": p.Target.ID, "specialized": batch[0]["isSpecialized"]})
			if err == nil {
				result.Imported += len(batch)
			}
			return err
		})
		if err != nil {
			return fail(err)
		}
	}
	// Reload through the original page API before target/shelf maintenance.
	current := existing
	if result.Imported > 0 {
		current, err = list(ctx, e.API, deptListPath, Record{"hosId": CorpID, "deptId": dept.ID, "flag": ""})
		if err != nil {
			return fail(err)
		}
	}
	currentByID := map[string]Record{}
	updates := []Record{}
	for _, record := range current {
		id := text(record["goodsId"])
		if _, ok := wanted[id]; !ok {
			continue
		}
		if text(record["flag"]) != "1" {
			return fail(fmt.Errorf("科室产品 %s 未启用，停止维护", id))
		}
		currentByID[id] = record
		if text(record["targetDeptId"]) != p.Target.ID {
			clone := Record{}
			for key, value := range record {
				clone[key] = value
			}
			for _, key := range []string{"stocName", "filterFlag", "goodsNum", "salemanName", "salemanCode", "lbsx", "shelfCodeG", "shelfNullFlag", "price", "charging", "upperDown", "isOftenUsed", "tempKind", "generalName"} {
				delete(clone, key)
			}
			clone["targetDeptId"] = p.Target.ID
			clone["targetDeptName"] = p.Target.Name
			updates = append(updates, clone)
		}
	}
	if len(currentByID) != len(wanted) {
		return fail(fmt.Errorf("原站未返回全部已导入科室产品，请核对导入结果"))
	}
	progress("设置请购目标", 45)
	err = submitSelection(updates, func(batch []Record) error {
		submitted = true
		_, err := call(ctx, e.API, modifyTargetPath, batch)
		if err == nil {
			result.TargetsUpdated += len(batch)
		}
		return err
	})
	if err != nil {
		return fail(err)
	}
	progress("维护普通与高值货位", 60)
	// Move only selected bindings that differ from the chosen first shelf; leave other products untouched.
	removals := []Record{}
	correct := map[string]bool{}
	for warehouseID, records := range bindings {
		for _, record := range records {
			id := text(record["id"])
			good, ok := wanted[id]
			if !ok {
				continue
			}
			typ := 1
			if good.PurMode == "20" {
				typ = 3
			}
			shelf := desired[typ]
			if warehouseID == shelf.WarehouseID && text(record["shelfCode"]) == shelf.Code {
				correct[id] = true
			} else {
				removals = append(removals, record)
			}
		}
	}
	err = submitSelection(removals, func(batch []Record) error {
		submitted = true
		_, err := call(ctx, e.API, shelfDeletePath, batch)
		return err
	})
	if err != nil {
		return fail(err)
	}
	warehouseIDs := []string{}
	seenWarehouses := map[string]bool{}
	for _, shelf := range desired {
		if !seenWarehouses[shelf.WarehouseID] {
			seenWarehouses[shelf.WarehouseID] = true
			warehouseIDs = append(warehouseIDs, shelf.WarehouseID)
		}
	}
	sort.Strings(warehouseIDs)
	for _, warehouseID := range warehouseIDs {
		needsMaintenance := false
		for id, good := range wanted {
			typ := 1
			if good.PurMode == "20" {
				typ = 3
			}
			if !correct[id] && desired[typ].WarehouseID == warehouseID {
				needsMaintenance = true
				break
			}
		}
		if !needsMaintenance {
			continue
		}
		candidates, err := list(ctx, e.API, shelfGoodsPath, Record{"hosId": CorpID, "stocId": warehouseID, "goodsName": ""})
		if err != nil {
			return fail(err)
		}
		byID := map[string]Record{}
		for _, record := range candidates {
			byID[text(record["goodsId"])] = record
		}
		for _, typ := range []int{1, 3} {
			shelf := desired[typ]
			if shelf.WarehouseID != warehouseID {
				continue
			}
			batchRecords := []Record{}
			for _, good := range p.Goods {
				if _, ok := wanted[good.ID]; !ok || correct[good.ID] {
					continue
				}
				goodType := 1
				if good.PurMode == "20" {
					goodType = 3
				}
				if goodType != typ {
					continue
				}
				candidate := byID[good.ID]
				if candidate == nil {
					return fail(fmt.Errorf("产品 %s 未出现在库房待维护列表，请核对已有货位", good.SPDID))
				}
				batchRecords = append(batchRecords, candidate)
			}
			err = submitSelection(batchRecords, func(batch []Record) error {
				submitted = true
				_, err := call(ctx, e.API, shelfImportPath, Record{"stockShelfVo": shelfDTOs[shelf.ID], "stockShelfGoods": batch})
				return err
			})
			if err != nil {
				return fail(err)
			}
		}
	}
	progress("核对导入与货位结果", 90)
	verified := map[string]bool{}
	for _, warehouseID := range warehouseIDs {
		records, err := list(ctx, e.API, shelfExistingPath, Record{"hosId": CorpID, "provId": warehouseID, "shelfCodeIds": []string{}})
		if err != nil {
			return fail(err)
		}
		for _, record := range records {
			good, ok := wanted[text(record["id"])]
			if !ok {
				continue
			}
			typ := 1
			if good.PurMode == "20" {
				typ = 3
			}
			shelf := desired[typ]
			if warehouseID == shelf.WarehouseID && text(record["shelfCode"]) == shelf.Code {
				verified[good.ID] = true
			}
		}
	}
	result.Maintained = len(verified)
	if len(verified) != len(wanted) {
		return fail(fmt.Errorf("有 %d 个产品未确认维护到目标货位", len(wanted)-len(verified)))
	}
	if len(updates) > 0 {
		records, err := list(ctx, e.API, deptListPath, Record{"hosId": CorpID, "deptId": dept.ID, "flag": ""})
		if err != nil {
			return fail(err)
		}
		for _, record := range records {
			if _, ok := wanted[text(record["goodsId"])]; ok && text(record["targetDeptId"]) != p.Target.ID {
				return fail(fmt.Errorf("请购目标尚未全部更新为 SPD运营中心"))
			}
		}
	}
	result.Status = "success"
	result.Message = "科室产品导入及货位维护完成"
	return result
}
