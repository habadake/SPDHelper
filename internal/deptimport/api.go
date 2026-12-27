package deptimport

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

const importQueryPath = "/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoImportQuery"
const importPath = "/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoImport"
const deptListPath = "/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoList"
const modifyTargetPath = "/spdHERPService/deptMgr/deptGoodsInfo/modifyTarget"
const targetPath = "/spdHERPService/baseData/stocInfoMgr/stocInfo/getDeptsInfoByDept"
const shelfListPath = "/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/queryStockShelfList"
const shelfGoodsPath = "/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/get4ImportToShelfGoods"
const shelfExistingPath = "/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/queryShelfGoodsLists"
const shelfImportPath = "/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/importStockShelfGoods"
const shelfDeletePath = "/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/deleteStockShelfGoods"

type Record = map[string]any
type API interface {
	Do(context.Context, string, any) (map[string]json.RawMessage, error)
}

func text(value any) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(value)
}
func decode(raw json.RawMessage, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(out)
}
func call(ctx context.Context, api API, path string, payload any) (json.RawMessage, error) {
	response, e := api.Do(ctx, path, payload)
	if e != nil {
		return nil, e
	}
	if strings.Trim(string(response["code"]), "\"") != "0" {
		var message string
		_ = json.Unmarshal(response["msg"], &message)
		if len([]rune(message)) > 500 {
			message = string([]rune(message)[:500])
		}
		if message == "" {
			message = "原站未确认操作成功"
		}
		return nil, fmt.Errorf("%s", message)
	}
	return response["data"], nil
}
func list(ctx context.Context, api API, path string, query Record) ([]Record, error) {
	result := []Record{}
	for page := 1; page <= 1000; page++ {
		data, e := call(ctx, api, path, Record{"orderBy": "", "queryObject": query, "page": page, "rows": 200})
		if e != nil {
			return nil, e
		}
		var parsed struct {
			Data  []Record `json:"data"`
			Total int      `json:"total"`
		}
		if e = decode(data, &parsed); e != nil {
			return nil, fmt.Errorf("原站列表响应格式不正确")
		}
		result = append(result, parsed.Data...)
		if len(result) >= parsed.Total {
			return result, nil
		}
		if len(parsed.Data) == 0 {
			return nil, fmt.Errorf("原站列表分页提前结束")
		}
	}
	return nil, fmt.Errorf("原站列表超过分页限制")
}
func array(ctx context.Context, api API, path string, payload any) ([]Record, error) {
	data, e := call(ctx, api, path, payload)
	if e != nil {
		return nil, e
	}
	var result []Record
	if e = decode(data, &result); e != nil {
		return nil, fmt.Errorf("原站目录响应格式不正确")
	}
	return result, nil
}

// The original SPD pages submit the complete selection as one array.
func submitSelection(records []Record, submit func([]Record) error) error {
	if len(records) == 0 {
		return nil
	}
	return submit(records)
}

// Product DTOs are taken from the same original query used by the Vue import page.
func hydrate(ctx context.Context, api API, goods []Good) (map[string]Record, error) {
	wanted := map[string]bool{}
	for _, g := range goods {
		wanted[g.ID] = true
	}
	result := map[string]Record{}
	accept := func(records []Record) {
		for _, record := range records {
			id := text(record["id"])
			if wanted[id] && text(record["flag"]) == "1" {
				result[id] = record
			}
		}
	}
	if len(goods) <= 20 {
		for _, g := range goods {
			records, e := list(ctx, api, importQueryPath, Record{"hosId": CorpID, "deptId": "", "goodsName": g.SPDID})
			if e != nil {
				return nil, e
			}
			accept(records)
		}
	} else {
		records, e := list(ctx, api, importQueryPath, Record{"hosId": CorpID, "deptId": "", "goodsName": ""})
		if e != nil {
			return nil, e
		}
		accept(records)
	}
	for _, g := range goods {
		if result[g.ID] == nil {
			return nil, fmt.Errorf("产品 %s 不在原站可导入列表中，请刷新产品状态后重试", g.SPDID)
		}
	}
	return result, nil
}
