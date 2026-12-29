package deptimport

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
)

const productImportBatchSize = 50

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
}

func (e *Engine) Department(ctx context.Context, dept Department, p Preparation, maintained DepartmentMaintenance, dtos map[string]Record, progress func(string, int)) (result DepartmentResult) {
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

	progress("核对产品启用状态", 5)
	fresh, err := e.Source.Recheck(ctx, p.Goods)
	if err != nil {
		return fail(fmt.Errorf("执行前重新核对产品状态失败"))
	}
	result.Skipped = len(p.Goods) - len(fresh)
	if len(fresh) == 0 {
		result.Status, result.Message = "skipped", "执行前产品已全部停用或失效"
		return result
	}
	originalModes := make(map[string]string, len(p.Goods))
	for _, good := range p.Goods {
		originalModes[good.ID] = good.PurMode
	}
	for _, good := range fresh {
		if originalModes[good.ID] != good.PurMode {
			return fail(fmt.Errorf("产品属性已变化，请刷新产品后重新执行"))
		}
	}
	if maintained.DuplicateGood != "" {
		return fail(fmt.Errorf("科室存在重复产品记录 %s，请先核对", maintained.DuplicateGood))
	}
	var eligible, missing []Good
	targetChanges := map[string]bool{}
	for _, good := range fresh {
		record, exists := maintained.Goods[good.ID]
		if exists && record.Flag != "1" {
			result.Skipped++
			continue
		}
		eligible = append(eligible, good)
		if !exists {
			missing = append(missing, good)
			continue
		}
		result.Existing++
		if record.TargetID != p.Target.ID {
			targetChanges[good.ID] = true
		}
	}
	if len(eligible) == 0 {
		result.Status, result.Message = "skipped", "所选产品在该科室均已停用，不自动恢复"
		return result
	}
	var pending []Good
	for _, good := range eligible {
		if maintained.Shelved[good.ID] {
			result.Maintained++
		} else {
			pending = append(pending, good)
		}
	}
	if len(missing) == 0 && len(targetChanges) == 0 && len(pending) == 0 {
		result.Status, result.Message = "success", "科室产品和货位均已维护"
		return result
	}

	if len(missing) > 0 || len(targetChanges) > 0 {
		targets, err := array(ctx, e.API, targetPath, Record{"id": dept.ID, "hosId": CorpID})
		if err != nil {
			return fail(err)
		}
		allowed := false
		for _, target := range targets {
			if text(target["stockId"]) == p.Target.ID {
				allowed = true
				break
			}
		}
		if !allowed {
			return fail(fmt.Errorf("该科室未配置请购目标 SPD运营中心，请先在原站配置科室请购关系"))
		}
	}

	// Resolve shelves only for selected products that have no shelf in this department.
	var shelfBatches []shelfBatch
	if len(pending) > 0 {
		shelfBatches, err = e.planShelves(ctx, dept.ID, pending, maintained.Occupied)
		if err != nil {
			return fail(err)
		}
	}
	if len(missing) > 0 {
		progress("导入缺少的科室产品", 20)
		var unresolved []Good
		for _, good := range missing {
			if dtos[good.ID] == nil {
				unresolved = append(unresolved, good)
			}
		}
		if len(unresolved) > 0 {
			records, err := hydrate(ctx, e.API, unresolved)
			if err != nil {
				return fail(err)
			}
			maps.Copy(dtos, records)
		}
		groups := map[string][]Record{}
		for _, good := range missing {
			dto := dtos[good.ID]
			if text(dto["purMode"]) != good.PurMode {
				return fail(fmt.Errorf("产品属性已变化，请刷新产品后重新执行"))
			}
			key := text(dto["isSpecialized"])
			groups[key] = append(groups[key], dto)
		}
		groupKeys := make([]string, 0, len(groups))
		for key := range groups {
			groupKeys = append(groupKeys, key)
		}
		sort.Strings(groupKeys)
		for _, key := range groupKeys {
			for batch := range slices.Chunk(groups[key], productImportBatchSize) {
				submitted = true
				_, err := call(ctx, e.API, importPath, Record{"hosId": CorpID, "hosName": p.HospitalName, "deptId": dept.ID, "deptName": dept.Name, "hosGoodsInfos": batch, "targetDeptId4imp": p.Target.ID, "specialized": batch[0]["isSpecialized"]})
				if err != nil {
					return fail(err)
				}
				result.Imported += len(batch)
			}
		}
		current, err := e.Source.DepartmentGoods(ctx, dept.ID, missing)
		if err != nil {
			return fail(fmt.Errorf("核对新增科室产品失败：%w", err))
		}
		for _, good := range missing {
			if current[good.ID].Flag != "1" {
				return fail(fmt.Errorf("数据库未确认科室产品 %s 已启用", good.SPDID))
			}
			if current[good.ID].TargetID != p.Target.ID {
				targetChanges[good.ID] = true
			}
		}
	}
	if len(targetChanges) > 0 {
		progress("设置请购目标", 45)
		updates, err := e.targetUpdates(ctx, dept.ID, p.Target, targetChanges)
		if err != nil {
			return fail(err)
		}
		if len(updates) > 0 {
			submitted = true
			if _, err = call(ctx, e.API, modifyTargetPath, updates); err != nil {
				return fail(err)
			}
			result.TargetsUpdated = len(updates)
			var changed []Good
			for _, good := range eligible {
				if targetChanges[good.ID] {
					changed = append(changed, good)
				}
			}
			current, err := e.Source.DepartmentGoods(ctx, dept.ID, changed)
			if err != nil {
				return fail(fmt.Errorf("核对请购目标失败：%w", err))
			}
			for _, good := range changed {
				if current[good.ID].Flag != "1" || current[good.ID].TargetID != p.Target.ID {
					return fail(fmt.Errorf("请购目标尚未全部更新为 SPD运营中心"))
				}
			}
		}
	}

	if len(shelfBatches) > 0 {
		progress("维护缺少的普通与高值货位", 60)
		warehouseGoods := map[string][]Good{}
		for _, batch := range shelfBatches {
			id := batch.Shelf.WarehouseID
			warehouseGoods[id] = append(warehouseGoods[id], batch.Goods...)
		}
		candidates := map[string]map[string]Record{}
		for _, batch := range shelfBatches {
			id := batch.Shelf.WarehouseID
			if candidates[id] == nil {
				records, err := e.shelfCandidates(ctx, id, warehouseGoods[id])
				if err != nil {
					return fail(err)
				}
				candidates[id] = records
			}
			records := make([]Record, 0, len(batch.Goods))
			for _, good := range batch.Goods {
				records = append(records, candidates[id][good.ID])
			}
			for chunk := range slices.Chunk(records, productImportBatchSize) {
				submitted = true
				if _, err := call(ctx, e.API, shelfImportPath, Record{"stockShelfVo": batch.DTO, "stockShelfGoods": chunk}); err != nil {
					return fail(err)
				}
			}
		}
		progress("从数据库核对新增货位", 90)
		bindings, err := e.Source.ShelfBindings(ctx, dept.ID, pending)
		if err != nil {
			return fail(fmt.Errorf("核对新增货位失败：%w", err))
		}
		expected := map[string]string{}
		for _, batch := range shelfBatches {
			for _, good := range batch.Goods {
				expected[good.ID] = batch.Shelf.ID
			}
		}
		for _, binding := range bindings {
			if shelfID, ok := expected[binding.GoodsID]; ok && shelfID == binding.ShelfID {
				delete(expected, binding.GoodsID)
				result.Maintained++
			}
		}
		if len(expected) > 0 {
			return fail(fmt.Errorf("有 %d 个产品未确认维护到目标货位", len(expected)))
		}
	}
	result.Status, result.Message = "success", "科室产品导入及货位维护完成"
	return result
}

type shelfBatch struct {
	Shelf Shelf
	DTO   Record
	Goods []Good
}

func (e *Engine) planShelves(ctx context.Context, deptID string, pending []Good, occupied map[string]bool) ([]shelfBatch, error) {
	layout, err := e.Source.Layout(ctx, deptID)
	if err != nil {
		return nil, fmt.Errorf("读取科室库房或货位失败：%w", err)
	}
	groups := map[int][]Good{}
	for _, good := range pending {
		typ := 1
		if good.PurMode == "20" {
			typ = 3
		}
		groups[typ] = append(groups[typ], good)
	}
	exclusive := map[string]bool{}
	for _, warehouse := range layout.Warehouses {
		exclusive[warehouse.ID] = warehouse.Exclusive
	}
	shelves := map[int]Shelf{}
	for _, shelf := range layout.Shelves {
		if _, ok := shelves[shelf.Type]; !ok {
			shelves[shelf.Type] = shelf
		}
	}
	var batches []shelfBatch
	warehouseDTOs := map[string]map[string]Record{}
	for _, typ := range []int{1, 3} {
		goods := groups[typ]
		if len(goods) == 0 {
			continue
		}
		shelf := shelves[typ]
		if shelf.ID == "" {
			return nil, fmt.Errorf("科室缺少类型 %d 的有效货位（1普通/3高值），未提交导入", typ)
		}
		if exclusive[shelf.WarehouseID] {
			if len(goods) > 1 {
				return nil, fmt.Errorf("专属库房货位只能绑定一种产品，未提交导入")
			}
			if occupied[shelf.ID] {
				return nil, fmt.Errorf("专属货位已绑定其他产品，未提交导入")
			}
		}
		if warehouseDTOs[shelf.WarehouseID] == nil {
			records, err := array(ctx, e.API, shelfListPath, Record{"hosId": CorpID, "provId": shelf.WarehouseID})
			if err != nil {
				return nil, err
			}
			byID := map[string]Record{}
			for _, record := range records {
				byID[text(record["id"])] = record
			}
			warehouseDTOs[shelf.WarehouseID] = byID
		}
		dto := warehouseDTOs[shelf.WarehouseID][shelf.ID]
		if text(dto["kind"]) != "20" || text(dto["shelfType"]) != fmt.Sprint(typ) || text(dto["provId"]) != shelf.WarehouseID || text(dto["shelfCode"]) != shelf.Code {
			return nil, fmt.Errorf("货位状态已变化，请重新执行")
		}
		batches = append(batches, shelfBatch{Shelf: shelf, DTO: dto, Goods: goods})
	}
	return batches, nil
}

func (e *Engine) shelfCandidates(ctx context.Context, warehouseID string, goods []Good) (map[string]Record, error) {
	wanted := map[string]bool{}
	for _, good := range goods {
		wanted[good.ID] = true
	}
	found := map[string]Record{}
	err := visitPages(ctx, e.API, shelfGoodsPath, Record{"hosId": CorpID, "stocId": warehouseID, "goodsName": ""}, func(records []Record) bool {
		for _, record := range records {
			if id := text(record["goodsId"]); wanted[id] {
				found[id] = record
			}
		}
		return len(found) == len(wanted)
	})
	if err != nil {
		return nil, err
	}
	for _, good := range goods {
		if found[good.ID] == nil {
			return nil, fmt.Errorf("产品 %s 未出现在库房待维护列表，请核对已有货位", good.SPDID)
		}
	}
	return found, nil
}

func (e *Engine) targetUpdates(ctx context.Context, deptID string, target Department, wanted map[string]bool) ([]Record, error) {
	var updates []Record
	found := map[string]bool{}
	err := visitPages(ctx, e.API, deptListPath, Record{"hosId": CorpID, "deptId": deptID, "flag": ""}, func(records []Record) bool {
		for _, record := range records {
			id := text(record["goodsId"])
			if !wanted[id] || found[id] || text(record["flag"]) != "1" {
				continue
			}
			found[id] = true
			if text(record["targetDeptId"]) == target.ID {
				continue
			}
			clone := maps.Clone(record)
			for _, key := range []string{"stocName", "filterFlag", "goodsNum", "salemanName", "salemanCode", "lbsx", "shelfCodeG", "shelfNullFlag", "price", "charging", "upperDown", "isOftenUsed", "tempKind", "generalName"} {
				delete(clone, key)
			}
			clone["targetDeptId"] = target.ID
			clone["targetDeptName"] = target.Name
			updates = append(updates, clone)
		}
		return len(found) == len(wanted)
	})
	if err != nil {
		return nil, err
	}
	if len(found) != len(wanted) {
		return nil, fmt.Errorf("原站未返回全部待更新的科室产品")
	}
	return updates, nil
}
