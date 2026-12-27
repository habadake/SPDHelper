package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
	"strings"
	"time"
)

type consumeRow struct {
	Code, Billing, Patient, Record                                                         string
	StockID, DeptID, Dept, GoodsID, Name, Spec, Maker, Supplier, Price, BillingID, Problem string
}

func lookupConsume(ctx context.Context, db *sql.DB, input []consumeRow) ([]consumeRow, error) {
	depts, err := db.QueryContext(ctx, "SELECT id,COALESCE(NULLIF(ename,''),cname,'') FROM sys_org WHERE corp_id=? AND flag='1' AND NOT (remark <=> 'unused')", deptimport.CorpID)
	if err != nil {
		return nil, err
	}
	defer depts.Close()
	ids := map[string]string{}
	for depts.Next() {
		var id, name string
		if err = depts.Scan(&id, &name); err != nil {
			return nil, err
		}
		name = strings.TrimSpace(name)
		if _, ok := ids[name]; ok {
			ids[name] = ""
		} else {
			ids[name] = id
		}
	}
	if err = depts.Err(); err != nil {
		return nil, err
	}
	counts := map[string]int{}
	args := []any{deptimport.CorpID}
	for _, r := range input {
		if counts[r.Code] == 0 {
			args = append(args, r.Code)
		}
		counts[r.Code]++
	}
	rows, err := db.QueryContext(ctx, `SELECT s.unique_code,s.id,s.dept_id,COALESCE(NULLIF(d.ename,''),d.cname,''),s.hos_goods_id,
 COALESCE(h.goods_name,''),COALESCE(h.goods_gg,''),COALESCE(h.hos_mfrs_name,''),COALESCE(c.cname,''),COALESCE(s.price,h.price,0)
 FROM hos_stockpile s LEFT JOIN sys_org d ON d.id=s.dept_id
 LEFT JOIN hos_goods_info h ON h.id=s.hos_goods_id
 LEFT JOIN bas_company_info c ON c.id=COALESCE(NULLIF(s.prov_id,''),h.prov_id)
 WHERE s.hos_id=? AND s.dept_id!='h00a2org-11899' AND s.qty>0 AND s.unique_code IN (?`+strings.Repeat(",?", len(args)-2)+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stocks := map[string]consumeRow{}
	for rows.Next() {
		var r consumeRow
		if err = rows.Scan(&r.Code, &r.StockID, &r.DeptID, &r.Dept, &r.GoodsID, &r.Name, &r.Spec, &r.Maker, &r.Supplier, &r.Price); err != nil {
			return nil, err
		}
		if _, ok := stocks[r.Code]; ok {
			r = consumeRow{Code: r.Code, Problem: "存在多条科室库存"}
		}
		stocks[r.Code] = r
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	out := make([]consumeRow, len(input))
	for i, v := range input {
		r, ok := stocks[v.Code]
		if !ok {
			out[i] = consumeRow{Code: v.Code, Dept: "（材料不在科室库）", Problem: "已跳过"}
			continue
		}
		r.Patient, r.Record, r.Billing = v.Patient, v.Record, v.Billing
		r.BillingID = ids[v.Billing]
		switch {
		case r.Problem != "":
		case v.Code == "":
			r.Problem = "唯一码为空"
		case counts[v.Code] > 1:
			r.Problem = "唯一码重复"
		case r.Name == "" || r.Dept == "":
			r.Problem = "库存资料不完整"
		case r.Patient == "" || r.Record == "":
			r.Problem = "病人信息不完整"
		case r.Billing == "" || r.BillingID == "":
			r.Problem = "计费科室为空、不存在或重名"
		}
		out[i] = r
	}
	return out, nil
}

func (s *Server) consume(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	fail := func(status int, msg string) { respond(w, status, map[string]string{"message": msg}) }
	var input []consumeRow
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&input) != nil || len(input) == 0 || len(input) > 10000 {
		fail(400, "请导入 1 至 10000 条记录")
		return
	}
	for i, v := range input {
		input[i].Code = strings.ToUpper(strings.TrimSpace(v.Code))
		input[i].Patient = strings.TrimSpace(v.Patient)
		input[i].Record = strings.TrimSpace(v.Record)
		input[i].Billing = strings.TrimSpace(v.Billing)
	}
	save := r.URL.Path == "/api/consume/save"
	if save {
		s.consumeMu.Lock()
		defer s.consumeMu.Unlock()
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		fail(503, "库存数据库不可用")
		return
	}
	rows, err := lookupConsume(r.Context(), service.DB, input)
	if err != nil {
		s.materialError(w, err)
		return
	}
	if !save {
		respond(w, 200, rows)
		return
	}
	first := rows[0]
	for i, v := range rows {
		if v.Problem != "" || v != input[i] || v.Patient != first.Patient || v.Record != first.Record || v.DeptID != first.DeptID || v.BillingID != first.BillingID {
			fail(409, "库存、科室或病人信息不一致，请重新导入核对")
			return
		}
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		fail(401, "请重新登录")
		return
	}
	defer func() { _ = s.Store.Update(cookie.Value, login) }()
	bill, err := s.saveConsumption(r.Context(), login, rows)
	if err != nil {
		fail(502, err.Error())
		return
	}
	respond(w, 200, map[string]string{"bill": bill})
}

const consumePath = "/spdHERPService/stockMgr/uniqueConsume/"

func (s *Server) saveConsumption(ctx context.Context, login *spd.Session, rows []consumeRow) (string, error) {
	var profile struct {
		Data struct{ UserID, CorpID, CorpName string }
	}
	_ = json.Unmarshal(login.LoginResult, &profile)
	user := profile.Data
	if user.UserID == "" || user.CorpID != deptimport.CorpID || user.CorpName == "" {
		return "", fmt.Errorf("登录人或医院信息无效")
	}
	call := func(action string, payload any) (json.RawMessage, error) {
		obj, err := s.SPD.DoJSON(ctx, login, "POST", consumePath+action, payload)
		if err != nil {
			return nil, fmt.Errorf("SPD 请求异常，请核对原站记录")
		}
		if strings.Trim(string(obj["code"]), "\"") != "0" {
			var msg string
			_ = json.Unmarshal(obj["msg"], &msg)
			return nil, fmt.Errorf("SPD 未确认成功 %s", msg)
		}
		return obj["data"], nil
	}
	goods := make([]map[string]json.RawMessage, 0, len(rows))
	for _, r := range rows {
		data, err := call("sickerBillingQuery", map[string]string{"deptId": r.DeptID, "hosId": user.CorpID, "uniqueCode": r.Code})
		if err != nil {
			return "", err
		}
		var list []map[string]json.RawMessage
		if json.Unmarshal(data, &list) != nil || len(list) != 1 {
			return "", fmt.Errorf("%s 无法唯一匹配库存", r.Code)
		}
		item := list[0]
		for key, want := range map[string]string{"id": r.StockID, "uniqueCode": r.Code, "hosGoodsId": r.GoodsID, "deptId": r.DeptID} {
			if key == "deptId" && (len(item[key]) == 0 || string(item[key]) == "null" || string(item[key]) == `""`) {
				continue
			}
			if strings.Trim(string(item[key]), "\"") != want {
				return "", fmt.Errorf("%s 库存已变化", r.Code)
			}
		}
		item["execDeptId"] = json.RawMessage(`""`)
		item["isUnique"] = json.RawMessage("0")
		item["stockTableId"], item["goodsId"] = item["id"], item["hosGoodsId"]
		for _, key := range strings.Fields("id hosId hosGoodsId inTime barcode stocKind secCode hibcCode uniqueKind epc lastUpdateDatetime version surPkgId deptId index erpCode") {
			delete(item, key)
		}
		goods = append(goods, item)
	}
	r := rows[0]
	date := time.Now().In(time.FixedZone("CST", 8*3600))
	midnight := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
	data, err := call("saveSickerBilling", map[string]any{
		"outOrgId": user.CorpID, "outOrgName": user.CorpName, "outStockKind": 65, "outStockType": 20, "operation": "", "status": 30, "purMode": 20, "costKind": 0,
		"goodsList": goods, "filler": user.UserID, "auditor": user.UserID, "accounter": user.UserID, "interfaceStatus": false,
		"outDeptId": r.DeptID, "outDeptName": r.Dept, "patientId": r.Record, "patientName": r.Patient, "jfKind": "1", "jfDeptId": r.BillingID, "billingRoom": r.BillingID,
		"returnType": "科室消耗", "orderDate": midnight.UTC(), "patientInHosId": "", "hisPatientNo": "", "patientInMzId": "", "sex": "", "patientBedNum": "", "execDoctor": "", "execDoctorCode": "", "surNo": "", "diagnosis": "",
	})
	if err != nil {
		return "", err
	}
	var bill string
	if json.Unmarshal(data, &bill) != nil && len(data) > 0 && data[0] >= '0' && data[0] <= '9' {
		bill = string(data)
	}
	return bill, nil
}
