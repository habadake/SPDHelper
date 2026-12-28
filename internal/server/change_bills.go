package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/xlsx"
)

// Operate on the original bill, preserving its version and complete detail list.
func (s *Server) changeBillAction(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	mode := r.PathValue("mode")
	if mode != "delete" && mode != "approve" && mode != "reject" {
		respond(w, 400, map[string]string{"message": "不支持的单据操作"})
		return
	}
	var input struct {
		Version json.RawMessage `json:"version"`
		Review  string          `json:"review"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&input) != nil || len(input.Version) == 0 || string(input.Version) == "null" {
		respond(w, 400, map[string]string{"message": "单据版本缺失，请刷新后重试"})
		return
	}
	if mode == "reject" && strings.TrimSpace(input.Review) == "" {
		respond(w, 400, map[string]string{"message": "驳回时需填写审批意见！"})
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	defer func() { _ = s.Store.Update(cookie.Value, login) }()
	ctx := r.Context()
	id := r.PathValue("id")
	bill, err := s.SPD.DoJSON(ctx, login, "GET", changePath+"getById/"+url.PathEscape(id), nil)
	if err != nil {
		respond(w, 502, map[string]string{"message": err.Error()})
		return
	}
	status := strings.Trim(string(bill["status"]), `"`)
	if strings.Trim(string(bill["id"]), `"`) != id || len(bill["version"]) == 0 ||
		strings.Trim(string(bill["version"]), `"`) != strings.Trim(string(input.Version), `"`) ||
		(mode == "delete" && status != "10" && status != "40") ||
		(mode != "delete" && status != "20") {
		respond(w, 409, map[string]string{"message": "单据状态或版本已变化，请刷新后重新操作"})
		return
	}
	path := "delete"
	var payload any = map[string]any{"id": id, "version": bill["version"]}
	if mode != "delete" {
		path = "update"
		if err = s.prepareBillReview(ctx, login, bill, mode, input.Review); err != nil {
			respond(w, 422, map[string]string{"message": err.Error()})
			return
		}
		payload = bill
	}
	if _, err = changeCall(ctx, s.SPD, login, path, payload); err != nil {
		respond(w, 502, map[string]string{"message": "操作未确认，请核对单据状态：" + err.Error()})
		return
	}
	respond(w, 200, map[string]bool{"success": true})
}

func (s *Server) prepareBillReview(ctx context.Context, login *spd.Session, bill map[string]json.RawMessage, mode, review string) error {
	var details []map[string]json.RawMessage
	if json.Unmarshal(bill["subList"], &details) != nil || len(details) == 0 {
		return fmt.Errorf("请添加产品")
	}
	kind := strings.Trim(string(bill["maintainStatus"]), `"`)
	kindNumber, err := strconv.Atoi(kind)
	if err != nil {
		return fmt.Errorf("单据变更类型无效")
	}
	bill["maintainStatus"], _ = json.Marshal(kindNumber)
	// The original detail editor splits combined compliance values before updating.
	if kind == "111" || kind == "112" {
		for i, detail := range details {
			if kind == "111" {
				if err := splitBillDetailValue(detail, "oldValue", "regularDay", false); err != nil {
					return fmt.Errorf("第%d行合规天数原值无效：%w", i+1, err)
				}
				if err := splitBillDetailValue(detail, "newValue", "newRegularDay", false); err != nil {
					return fmt.Errorf("第%d行合规天数新值无效：%w", i+1, err)
				}
			} else if err := splitBillDetailValue(detail, "newValue", "regularType", true); err != nil {
				return fmt.Errorf("第%d行合规计算规则无效：%w", i+1, err)
			}
		}
		bill["subList"], _ = json.Marshal(details)
	}
	autoEffective := kind == "61" && len(bill["planEffectiveTime"]) > 0 && string(bill["planEffectiveTime"]) != "null" && string(bill["planEffectiveTime"]) != `""`
	if kind == "61" {
		bill["autoEffective"], _ = json.Marshal(autoEffective)
	}
	if mode == "approve" {
		if err := s.validateBillApproval(ctx, login, kind, details); err != nil {
			return err
		}
		bill["status"] = json.RawMessage("30")
		bill["expiredDate"], _ = json.Marshal(time.Now().UTC().Format("2006-01-02T15:04:05.000Z"))
		if autoEffective {
			bill["auditKind"] = json.RawMessage("1")
		}
	} else {
		bill["status"] = json.RawMessage("40")
		bill["expiredDate"] = json.RawMessage("null")
	}
	if !autoEffective {
		bill["planEffectiveTime"] = json.RawMessage("null")
	}
	bill["review"], _ = json.Marshal(review)
	bill["directlyThrowException"] = json.RawMessage("true")
	return nil
}

func splitBillDetailValue(detail map[string]json.RawMessage, valueKey, companionKey string, typeFirst bool) error {
	var combined string
	if err := json.Unmarshal(detail[valueKey], &combined); err != nil {
		return err
	}
	prefix, suffix, found := strings.Cut(combined, "-")
	kind, err := strconv.Atoi(prefix)
	if !found || err != nil {
		return fmt.Errorf("无法解析 %s", combined)
	}
	if typeFirst {
		detail[companionKey], _ = json.Marshal(kind)
		detail[valueKey], _ = json.Marshal(suffix)
	} else {
		if valueKey == "oldValue" && suffix == "null" {
			suffix = ""
		}
		detail[valueKey], _ = json.Marshal(kind)
		detail[companionKey], _ = json.Marshal(suffix)
	}
	return nil
}

func (s *Server) validateBillApproval(ctx context.Context, login *spd.Session, kind string, details []map[string]json.RawMessage) error {
	configs := map[string]string{}
	if kind == "10" || kind == "11" || kind == "60" {
		var err error
		configs, err = changeConfigs(ctx, s.SPD, login)
		if err != nil {
			return err
		}
	}
	if kind == "60" && configs["adjustCheckHisErpCode"] == "true" {
		if _, err := changeCall(ctx, s.SPD, login, "decideHisErpCode", details); err != nil {
			return err
		}
	}
	if kind == "60" && configs["isBysy"] == "true" {
		raw, err := changeCall(ctx, s.SPD, login, "decideHisErpCodeBys", details)
		var conflicts []json.RawMessage
		if err != nil {
			return err
		}
		if json.Unmarshal(raw, &conflicts) != nil || len(conflicts) > 0 {
			return fmt.Errorf("HIS 编码存在冲突或原版校验失败，请核对编码")
		}
	}
	if (kind == "10" || kind == "11") && configs["isLHYY"] == "true" {
		for i, detail := range details {
			if strings.Trim(string(detail["definitionField16"]), `"`) != "2" {
				return fmt.Errorf("第%d行在【产品信息审核-物价科】审核未完成，不允许变更", i+1)
			}
		}
	}
	if kind == "51" {
		ids := make([]json.RawMessage, 0, len(details))
		for _, detail := range details {
			ids = append(ids, detail["hosGoodsId"])
		}
		raw, err := changeCall(ctx, s.SPD, login, "isUnitPkgDef", ids)
		if err != nil {
			return err
		}
		var conflicts []json.RawMessage
		if json.Unmarshal(raw, &conflicts) != nil || len(conflicts) > 0 {
			return fmt.Errorf("存在产品单元含量未关闭，无法审核：%s", raw)
		}
	}
	if kind == "67" || kind == "113" || kind == "260" {
		for i, detail := range details {
			value := string(detail["newValue"])
			if value == "" || value == "null" || value == `""` {
				return fmt.Errorf("第%d行产品变更后的值为空", i+1)
			}
		}
	}
	if kind == "91" {
		var nonConsignment []map[string]json.RawMessage
		for _, detail := range details {
			if strings.Trim(string(detail["purMode"]), `"`) != "10" {
				nonConsignment = append(nonConsignment, detail)
			}
		}
		if len(nonConsignment) > 0 {
			_, err := changeCall(ctx, s.SPD, login, "decideGoodsOnWay", nonConsignment)
			return err
		}
	}
	return nil
}

func (s *Server) changeBills(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	defer func() { _ = s.Store.Update(cookie.Value, login) }()
	var data json.RawMessage
	if r.PathValue("id") == "" {
		var input struct {
			Page  int            `json:"page"`
			Rows  int            `json:"rows"`
			Query map[string]any `json:"queryObject"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&input) != nil || input.Page < 1 || input.Page > 100000000 || input.Rows < 1 || input.Rows > 200 {
			respond(w, 400, map[string]string{"message": "查询参数无效"})
			return
		}
		if keyword, _ := input.Query["keyword"].(string); strings.TrimSpace(keyword) != "" {
			service, ok := s.Materials.(*materials.Service)
			if !ok || service.DB == nil {
				detailFail(w, 503, "耗材数据库不可用")
				return
			}
			hosID, _ := purchaseOrderIdentity(login.LoginResult)
			if hosID == "" {
				detailFail(w, 403, "未获取到登录机构，请重新登录")
				return
			}
			ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
			defer cancel()
			result, err := searchChangeBills(ctx, service.DB, hosID, input.Query, input.Page, input.Rows)
			if err != nil {
				detailFail(w, 500, "产品变更单查询失败")
				return
			}
			respond(w, 200, result)
			return
		}
		delete(input.Query, "keyword")
		data, err = changeCall(r.Context(), s.SPD, login, "listByPage", map[string]any{"page": input.Page, "rows": input.Rows, "queryObject": input.Query, "orderBy": ""})
	} else {
		obj, e := s.SPD.DoJSON(r.Context(), login, "GET", changePath+"getById/"+url.PathEscape(r.PathValue("id")), nil)
		err = e
		if err == nil {
			data, _ = json.Marshal(obj)
			if r.PathValue("mode") == "transit" {
				data, err = s.changeTransit(r.Context(), login, obj)
			}
		}
	}
	if err != nil {
		respond(w, 502, map[string]string{"message": fmt.Sprint(err)})
		return
	}
	respond(w, 200, data)
}

var tableIDPattern = regexp.MustCompile("^[a-zA-Z0-9_-]{1,80}$")

func (s *Server) tableLayout(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	id := r.PathValue("id")
	if !tableIDPattern.MatchString(id) {
		respond(w, 400, nil)
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, nil)
		return
	}
	db, err := sql.Open("sqlite", filepath.Join(s.Config.Server.DataDir, "user-preferences.sqlite"))
	if err != nil {
		s.layoutError(w, err)
		return
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := r.Context()
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		s.layoutError(w, err)
		return
	}
	if _, err = db.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS table_layouts(username TEXT NOT NULL, table_id TEXT NOT NULL, configuration TEXT NOT NULL, PRIMARY KEY(username,table_id))"); err != nil {
		s.layoutError(w, err)
		return
	}
	if r.Method == "PUT" {
		var data map[string]any
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&data) != nil || data == nil {
			respond(w, 400, nil)
			return
		}
		raw, _ := json.Marshal(data)
		_, err = db.ExecContext(ctx, "INSERT INTO table_layouts VALUES(?,?,?) ON CONFLICT(username,table_id) DO UPDATE SET configuration=excluded.configuration", login.Username, id, string(raw))
		if err != nil {
			s.layoutError(w, err)
			return
		}
		respond(w, 200, data)
		return
	}
	var raw string
	err = db.QueryRowContext(ctx, "SELECT configuration FROM table_layouts WHERE username=? AND table_id=?", login.Username, id).Scan(&raw)
	if err == sql.ErrNoRows {
		respond(w, 200, nil)
		return
	}
	if err != nil {
		s.layoutError(w, err)
		return
	}
	respond(w, 200, json.RawMessage(raw))
}

func (s *Server) tableExport(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	var input struct {
		Columns []string
		Rows    [][]string
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&input) != nil || len(input.Columns) == 0 || len(input.Columns) > 200 {
		respond(w, 400, nil)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", "attachment; filename=transit.xlsx")
	_ = xlsx.Write(w, input.Columns, input.Rows)
}
