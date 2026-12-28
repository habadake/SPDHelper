package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

const changePath = "/spdHERPService/hosGoodsChgMain/"

type changeOperation struct {
	status  int
	column  string
	target  string
	oldCode int
}

var changeOperations = map[string]changeOperation{
	"enable": {10, "flag", "1", 11}, "disable": {11, "flag", "0", 10},
	"purchase-on": {30, "can_purchase", "1", 31}, "purchase-off": {31, "can_purchase", "0", 30},
	"charge-on": {40, "charging", "1", 41}, "charge-off": {41, "charging", "0", 40},
	"temporary-on": {20, "temp_purchase", "1", 21}, "temporary-off": {21, "temp_purchase", "0", 20},
	"his-auto": {60, "erp_code", "", 0}, "his-manual": {60, "erp_code", "", 0},
	"tender":    {110, "ext_datetime2", "", 0},
	"stock-off": {115, "ext_int8", "1", 0}, "stock-on": {115, "ext_int8", "0", 0},
}

type changeSelection struct {
	deptimport.Selection
	NewValue string `json:"new_value,omitempty"`
}

type changeRequest struct {
	Operation     string            `json:"operation"`
	Selections    []changeSelection `json:"selections"`
	Remark        string            `json:"remark"`
	Submit        bool              `json:"submit"`
	AcceptWarning bool              `json:"accept_warning"`
}

type changeGood struct {
	changeSelection
	ID            string  `json:"id"`
	Name          string  `json:"name"`
	Specification string  `json:"specification"`
	OldValue      string  `json:"old_value"`
	PurMode       string  `json:"-"`
	Unit          string  `json:"unit"`
	Supplier      string  `json:"supplier"`
	Manufacturer  string  `json:"manufacturer"`
	Certificate   string  `json:"certificate"`
	Price         float64 `json:"price"`
	MiGG          *string `json:"-"`
	MiType        *string `json:"-"`
	FieldCode3    *string `json:"-"`
}

func readChangeRequest(w http.ResponseWriter, r *http.Request, limit int) (changeRequest, changeOperation, bool) {
	var input changeRequest
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	d.DisallowUnknownFields()
	err := d.Decode(&input)
	var extra any
	op, valid := changeOperations[input.Operation]
	if err != nil || d.Decode(&extra) != io.EOF || !valid || len(input.Selections) == 0 || len(input.Selections) > limit {
		respond(w, 400, map[string]string{"message": "变更操作或目标数量无效"})
		return input, op, false
	}
	return input, op, true
}

func loadChangeGoods(ctx context.Context, db *sql.DB, selections []changeSelection, op changeOperation) ([]changeGood, int, error) {
	unique := make(map[string]changeSelection)
	keys := make([]string, 0, len(selections))
	for _, selection := range selections {
		id, err := strconv.ParseUint(selection.SPDID, 10, 63)
		if err != nil || selection.SupplierID == "" || len(selection.SupplierID) > 128 {
			return nil, 0, fmt.Errorf("耗材 ID 或供应商无效")
		}
		selection.SPDID = strconv.FormatUint(id, 10)
		key := selection.SPDID + "|" + selection.SupplierID
		if _, ok := unique[key]; !ok {
			keys = append(keys, key)
			unique[key] = selection
		}
	}
	loaded := make(map[string]changeGood)
	for start := 0; start < len(keys); start += 200 {
		end := min(start+200, len(keys))
		args := []any{deptimport.CorpID}
		conditions := make([]string, 0, end-start)
		for _, key := range keys[start:end] {
			selection := unique[key]
			conditions = append(conditions, "(CAST(SUBSTRING_INDEX(h.id,'-',-1) AS SIGNED)=? AND h.prov_id=?)")
			args = append(args, selection.SPDID, selection.SupplierID)
		}
		value := "COALESCE(CAST(h." + op.column + " AS CHAR),'')"
		if op.oldCode != 0 {
			value = "IF(h." + op.column + "='1','1','0')"
		}
		if op.status == 110 {
			value = "COALESCE(DATE_FORMAT(h.ext_datetime2,'%Y-%m-%d %H:%i:%s'),'')"
		}
		query := `SELECT h.id,CAST(SUBSTRING_INDEX(h.id,'-',-1) AS SIGNED),h.prov_id,COALESCE(h.goods_name,''),COALESCE(h.goods_gg,''),` + value + `,COALESCE(h.pur_mode,''),COALESCE(h.unit,''),COALESCE(c.cname,''),COALESCE(h.hos_mfrs_name,''),COALESCE(h.price,0),COALESCE((SELECT MAX(p.certificate_code) FROM prov_goods_info p WHERE p.erp_code=h.code AND p.prov_id=h.prov_id AND p.spd_goods_code=CONCAT('good-',h.spd_goods_code)),''),h.mi_gg,h.mi_type,h.field_code3 FROM hos_goods_info h LEFT JOIN bas_company_info c ON c.id=h.prov_id WHERE h.hos_id=? AND (` + strings.Join(conditions, " OR ") + ")"
		rows, err := db.QueryContext(ctx, query, args...)
		if err != nil {
			return nil, 0, err
		}
		for rows.Next() {
			var good changeGood
			if err = rows.Scan(&good.ID, &good.SPDID, &good.SupplierID, &good.Name, &good.Specification, &good.OldValue, &good.PurMode, &good.Unit, &good.Supplier, &good.Manufacturer, &good.Price, &good.Certificate, &good.MiGG, &good.MiType, &good.FieldCode3); err != nil {
				rows.Close()
				return nil, 0, err
			}
			key := good.SPDID + "|" + good.SupplierID
			if previous, ok := loaded[key]; ok && previous.ID != good.ID {
				rows.Close()
				return nil, 0, fmt.Errorf("物资 %s 对应多个商品 ID", good.SPDID)
			}
			good.changeSelection = unique[key]
			loaded[key] = good
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, 0, err
		}
	}
	result := make([]changeGood, 0, len(keys))
	seen := map[string]bool{}
	skipped := 0
	for _, key := range keys {
		good, ok := loaded[key]
		if !ok {
			return nil, 0, fmt.Errorf("物资 %s 已不存在，请刷新耗材列表", unique[key].SPDID)
		}
		if seen[good.ID] {
			continue
		}
		seen[good.ID] = true
		if op.target != "" && good.OldValue == op.target {
			skipped++
			continue
		}
		if op.target != "" {
			good.NewValue = op.target
		}
		result = append(result, good)
	}
	return result, skipped, nil
}

// Include unapproved change bills when allocating codes so pending changes cannot collide.
func usedHISCodes(ctx context.Context, db *sql.DB, pattern string) (map[string]bool, error) {
	rows, err := db.QueryContext(ctx, `SELECT erp_code FROM hos_goods_info WHERE hos_id=? AND erp_code LIKE ? UNION SELECT s.NEW_VALUE FROM hos_goods_chg_sub s JOIN hos_goods_chg_main m ON m.ID=s.BILL_ID JOIN hos_goods_info h ON h.id=s.HOS_GOODS_ID WHERE h.hos_id=? AND m.MAINTAIN_STATUS=60 AND m.STATUS IN (10,20) AND s.NEW_VALUE LIKE ?`, deptimport.CorpID, pattern, deptimport.CorpID, pattern)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var code string
		if err = rows.Scan(&code); err != nil {
			return nil, err
		}
		used[strings.ToUpper(code)] = true
	}
	return used, rows.Err()
}

func (s *Server) previewMaterialChange(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	input, op, ok := readChangeRequest(w, r, 50000)
	if !ok {
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		s.materialError(w, fmt.Errorf("数据库未初始化"))
		return
	}
	goods, skipped, err := loadChangeGoods(r.Context(), service.DB, input.Selections, op)
	if err != nil {
		respond(w, 422, map[string]string{"message": "无法读取目标耗材，请刷新后重试"})
		return
	}
	if input.Operation == "his-auto" {
		prefix := "L" + time.Now().In(time.FixedZone("CST", 8*3600)).Format("060102")
		used, err := usedHISCodes(r.Context(), service.DB, prefix+"%")
		if err != nil {
			s.materialError(w, err)
			return
		}
		seq := 9999
		for i := range goods {
			for seq > 0 && used[fmt.Sprintf("%s%04d", prefix, seq)] {
				seq--
			}
			if seq <= 0 {
				respond(w, 422, map[string]string{"message": "今日可分配的 HIS 编码不足"})
				return
			}
			goods[i].NewValue = fmt.Sprintf("%s%04d", prefix, seq)
			seq--
		}
	}
	respond(w, 200, map[string]any{"goods": goods, "skipped": skipped})
}

func changeDetails(goods []changeGood, op changeOperation, remark string) ([]map[string]any, error) {
	details := make([]map[string]any, 0, len(goods))
	for _, good := range goods {
		var oldValue, newValue any = good.OldValue, good.NewValue
		if op.oldCode != 0 {
			oldValue, newValue = op.oldCode, op.status
		}
		if op.status == 60 {
			code := strings.TrimSpace(good.NewValue)
			if code == "" || len([]rune(code)) > 36 {
				return nil, fmt.Errorf("HIS 编码不能为空或超过 36 个字符")
			}
			if len([]rune(good.OldValue)) > 36 {
				return nil, fmt.Errorf("物资 %s 的原 HIS 编码超过原版变更单字段长度", good.SPDID)
			}
			newValue = code
		}
		if op.status == 110 {
			date, err := time.Parse("2006-01-02", good.NewValue)
			if err != nil {
				return nil, fmt.Errorf("请选择有效的招标日期")
			}
			newValue = date.Format("2006-01-02 15:04:05")
		}
		if op.status == 115 && good.OldValue == "" {
			oldValue = nil
		}
		details = append(details, map[string]any{
			"id": "", "billId": "", "hosGoodsId": good.ID, "provGoodsId": nil,
			"oldValue": oldValue, "newValue": newValue,
			"oldMiGg": good.MiGG, "oldMiType": good.MiType,
			"unit": good.Unit, "hosGoodsName": good.Name, "cname": good.Supplier,
			"certificateCode": good.Certificate, "hosGoodsGg": good.Specification,
			"mfrsName": good.Manufacturer, "price": good.Price,
			"remark": remark, "purMode": good.PurMode, "fieldCode3": good.FieldCode3,
			"miGg": good.MiGG, "miType": good.MiType,
			"regularDay": "", "newRegularDay": "", "regularType": 0,
			"definitionField16": nil,
		})
	}
	return details, nil
}

func changeCall(ctx context.Context, client *spd.Client, login *spd.Session, path string, payload any) (json.RawMessage, error) {
	obj, err := client.DoJSON(ctx, login, "POST", changePath+path, payload)
	if err != nil {
		return nil, err
	}
	if strings.Trim(string(obj["code"]), `"`) != "0" {
		var msg string
		_ = json.Unmarshal(obj["msg"], &msg)
		if msg == "" {
			msg = "原站未确认操作成功"
		}
		return nil, fmt.Errorf("%s", strings.ReplaceAll(msg, "<br>", "\n"))
	}
	return obj["data"], nil
}

func changeConfigs(ctx context.Context, client *spd.Client, login *spd.Session) (map[string]string, error) {
	return branchConfigs(ctx, client, login, deptimport.CorpID)
}

func branchConfigs(ctx context.Context, client *spd.Client, login *spd.Session, corpID string) (map[string]string, error) {
	obj, err := client.DoJSON(ctx, login, "GET", "/platformService/sys/config/branchConfigsByComId/"+corpID, nil)
	if err != nil {
		return nil, err
	}
	var items []struct {
		Name  string          `json:"ename"`
		Value json.RawMessage `json:"val"`
	}
	if strings.Trim(string(obj["code"]), `"`) != "0" || json.Unmarshal(obj["data"], &items) != nil {
		return nil, fmt.Errorf("无法获取原版系统配置")
	}
	configs := make(map[string]string, len(items))
	for _, item := range items {
		configs[item.Name] = strings.Trim(string(item.Value), `"`)
	}
	return configs, nil
}

// Find candidate bills by the first product, then verify the complete set of details.
func matchingChangeBills(ctx context.Context, db *sql.DB, op changeOperation, details []map[string]any, remark, filler string) (map[string]bool, error) {
	query := `SELECT m.ID FROM hos_goods_chg_main m JOIN hos_goods_chg_sub s ON s.BILL_ID=m.ID WHERE m.MAINTAIN_STATUS=? AND s.HOS_GOODS_ID=? AND s.REMARK=?`
	args := []any{op.status, details[0]["hosGoodsId"], remark}
	if filler != "" {
		query += " AND m.FILLER=?"
		args = append(args, filler)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	var candidates []string
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		candidates = append(candidates, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	expected := map[string]string{}
	for _, d := range details {
		expected[fmt.Sprint(d["hosGoodsId"])] = fmt.Sprint(d["newValue"])
	}
	matches := map[string]bool{}
	for _, id := range candidates {
		rows, err := db.QueryContext(ctx, `SELECT HOS_GOODS_ID,COALESCE(NEW_VALUE,''),COALESCE(REMARK,'') FROM hos_goods_chg_sub WHERE BILL_ID=?`, id)
		if err != nil {
			return nil, err
		}
		count := 0
		matched := true
		seen := make(map[string]bool, len(expected))
		for rows.Next() {
			var goodsID, value, note string
			if err = rows.Scan(&goodsID, &value, &note); err != nil {
				rows.Close()
				return nil, err
			}
			want, ok := expected[goodsID]
			if !ok || want != value || note != remark || seen[goodsID] {
				matched = false
			}
			seen[goodsID] = true
			count++
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		if matched && count == len(details) {
			matches[id] = true
		}
	}
	return matches, nil
}

func (s *Server) submitMaterialChange(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	input, op, ok := readChangeRequest(w, r, 100)
	if !ok {
		return
	}
	input.Remark = strings.TrimSpace(input.Remark)
	if input.Remark == "" || len([]rune(input.Remark)) > 200 {
		respond(w, 400, map[string]string{"message": "请输入备注（最多200字）"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		s.materialError(w, fmt.Errorf("数据库未初始化"))
		return
	}
	s.changeMu.Lock()
	defer s.changeMu.Unlock()
	ctx := r.Context()
	goods, skipped, err := loadChangeGoods(ctx, service.DB, input.Selections, op)
	if err != nil {
		s.materialError(w, err)
		return
	}
	if len(goods) == 0 {
		respond(w, 200, map[string]any{"skipped": skipped, "count": 0})
		return
	}
	details, err := changeDetails(goods, op, input.Remark)
	if err != nil {
		respond(w, 422, map[string]string{"message": err.Error()})
		return
	}
	if input.Operation == "his-auto" {
		seen := map[string]bool{}
		for _, g := range goods {
			code := strings.ToUpper(strings.TrimSpace(g.NewValue))
			if seen[code] {
				respond(w, 422, map[string]string{"message": "自动分配的 HIS 编码重复"})
				return
			}
			seen[code] = true
			var count int
			err = service.DB.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM hos_goods_info WHERE hos_id=? AND erp_code=? AND id<>?) + (SELECT COUNT(*) FROM hos_goods_chg_sub s JOIN hos_goods_chg_main m ON m.ID=s.BILL_ID JOIN hos_goods_info h ON h.id=s.HOS_GOODS_ID WHERE h.hos_id=? AND m.MAINTAIN_STATUS=60 AND m.STATUS IN (10,20) AND s.NEW_VALUE=?)`, deptimport.CorpID, strings.TrimSpace(g.NewValue), g.ID, deptimport.CorpID, strings.TrimSpace(g.NewValue)).Scan(&count)
			if err != nil {
				s.materialError(w, err)
				return
			}
			if count > 0 {
				respond(w, 422, map[string]string{"message": "HIS 编码已存在或在待处理变更单中：" + g.NewValue})
				return
			}
		}
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		s.upstreamError(w, spd.ErrAuth)
		return
	}
	defer func() { _ = s.Store.Update(cookie.Value, login) }()
	status := 10
	if input.Submit && op.status != 10 && op.status != 11 {
		status = 20
	}
	configs := map[string]string{}
	if op.status == 60 || (op.status == 31 && status == 20) {
		configs, err = changeConfigs(ctx, s.SPD, login)
		if err != nil {
			respond(w, 502, map[string]string{"message": "读取关键信息变更配置失败：" + err.Error()})
			return
		}
	}
	if op.status == 60 && configs["adjustCheckHisErpCode"] == "true" {
		if _, err = changeCall(ctx, s.SPD, login, "decideHisErpCode", details); err != nil {
			respond(w, 422, map[string]string{"message": "HIS 编码校验失败：" + err.Error()})
			return
		}
	}
	if op.status == 60 && configs["isBysy"] == "true" {
		raw, err := changeCall(ctx, s.SPD, login, "decideHisErpCodeBys", details)
		var conflicts []json.RawMessage
		if err != nil || json.Unmarshal(raw, &conflicts) != nil || len(conflicts) > 0 {
			respond(w, 422, map[string]string{"message": "HIS 编码存在冲突或原版校验失败，请核对编码"})
			return
		}
	}
	payload := map[string]any{
		"id": "", "hosId": "", "maintainStatus": op.status, "status": status,
		"validationDate": nil, "expiredDate": nil, "review": "", "subList": details,
		"fillName": login.DisplayName, "attchementList": []any{},
		"addAttchementList": []any{}, "removeAttchementList": []any{},
		"autoEffective": false, "planEffectiveTime": nil, "directlyThrowException": true,
	}
	if status == 10 {
		raw, err := changeCall(ctx, s.SPD, login, "checkBeforeAdd", payload)
		if err != nil {
			respond(w, 502, map[string]string{"message": "保存前检查失败：" + err.Error()})
			return
		}
		warning := strings.TrimSpace(string(raw))
		var message string
		if json.Unmarshal(raw, &message) == nil {
			warning = message
		}
		if warning != "" && warning != "null" && warning != "[]" && warning != "{}" && !input.AcceptWarning {
			respond(w, 200, map[string]any{"warning": warning})
			return
		}
	}
	if status == 20 && op.status == 31 && configs["stopPurchaseValidOnWayBill"] == "true" {
		raw, err := changeCall(ctx, s.SPD, login, "decideGoodsOnWays4StopPurchase", details)
		if err != nil {
			respond(w, 502, map[string]string{"message": "停采在途检查失败：" + err.Error()})
			return
		}
		var transit []struct {
			ID string `json:"hosGoodsId"`
		}
		if json.Unmarshal(raw, &transit) != nil {
			respond(w, 502, map[string]string{"message": "在途检查返回无效"})
			return
		}
		blocked := map[string]bool{}
		for _, g := range transit {
			blocked[g.ID] = true
		}
		filtered := details[:0]
		for _, d := range details {
			if !blocked[fmt.Sprint(d["hosGoodsId"])] {
				filtered = append(filtered, d)
			} else {
				skipped++
			}
		}
		details = filtered
		payload["subList"] = details
		if len(details) == 0 {
			respond(w, 200, map[string]any{"count": 0, "skipped": skipped})
			return
		}
	}
	var profile struct {
		Data struct {
			UserID string `json:"userId"`
		} `json:"data"`
	}
	_ = json.Unmarshal(login.LoginResult, &profile)
	before, err := matchingChangeBills(ctx, service.DB, op, details, input.Remark, profile.Data.UserID)
	if err != nil {
		s.materialError(w, err)
		return
	}
	data, err := changeCall(ctx, s.SPD, login, "add", payload)
	if err != nil {
		respond(w, 502, map[string]string{"message": "变更单提交未确认，请先核对原站单据后再操作：" + err.Error()})
		return
	}
	var bill struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(data, &bill)
	if bill.ID == "" {
		for attempt := 0; attempt < 3; attempt++ {
			after, err := matchingChangeBills(ctx, service.DB, op, details, input.Remark, profile.Data.UserID)
			if err == nil {
				var fresh []string
				for id := range after {
					if !before[id] {
						fresh = append(fresh, id)
					}
				}
				if len(fresh) == 1 {
					bill.ID = fresh[0]
					break
				}
				if len(fresh) > 1 {
					break
				}
			}
			if attempt < 2 {
				select {
				case <-ctx.Done():
				case <-time.After(time.Second):
				}
			}
		}
	}
	respond(w, 200, map[string]any{"bill_id": bill.ID, "count": len(details), "skipped": skipped, "number_pending": bill.ID == ""})
}
