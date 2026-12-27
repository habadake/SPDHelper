package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"nimaime/spdhelper/internal/materials"
)

type logisticsSupplier struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Name    string `json:"name"`
	Created string `json:"created"`
	Status  string `json:"status"`
}

// Membership in the logistics directory is independent of company status.
const logisticsSupplierJoin = ` FROM lmm_bas_company_info c JOIN bas_company_info b ON b.id = c.id`

func readLogisticsSuppliers(ctx context.Context, db *sql.DB) ([]logisticsSupplier, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.id, COALESCE(b.code,''), COALESCE(b.cname,''),
 COALESCE(DATE_FORMAT(b.fill_date,'%Y-%m-%d %T'),''), COALESCE(b.status,'')`+
		logisticsSupplierJoin+` ORDER BY b.fill_date DESC, c.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []logisticsSupplier{}
	for rows.Next() {
		var item logisticsSupplier
		if err := rows.Scan(&item.ID, &item.Code, &item.Name, &item.Created, &item.Status); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Server) logisticsSuppliers(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	fail := func(status int, message string) { respond(w, status, map[string]string{"message": message}) }
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		fail(503, "后勤数据库不可用")
		return
	}
	if r.Method == http.MethodGet {
		ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
		defer cancel()
		rows, err := readLogisticsSuppliers(ctx, service.DB)
		if err != nil {
			fail(503, "后勤供应商列表读取失败，请重试")
			return
		}
		respond(w, 200, map[string]any{"rows": rows})
		return
	}

	var input struct {
		Action string `json:"action"`
		ID     string `json:"id"`
		Name   string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		fail(400, "供应商操作参数无效")
		return
	}
	// Keep the duplicate/status check and the upstream write together across tabs.
	s.logisticsSupplierMu.Lock()
	defer s.logisticsSupplierMu.Unlock()
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		fail(401, "登录已失效，请重新登录")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	const base = "/lmmService/basCompany/"
	var path string
	var payload any
	switch input.Action {
	case "create":
		name := strings.TrimSpace(input.Name)
		if name == "" || input.ID != "" {
			fail(400, "请填写供应商名称")
			return
		}
		var exists bool
		err = service.DB.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1"+logisticsSupplierJoin+" WHERE TRIM(b.cname) = ?)", name).Scan(&exists)
		if err != nil {
			fail(503, "无法核对后勤供应商名称，请重试")
			return
		}
		if exists {
			fail(409, "已有同名后勤供应商，请勿重复新增")
			return
		}
		path = base + "insert"
		payload = map[string]any{
			"id": "", "cname": name, "citys": []string{}, "address": "", "linkman": "",
			"contactWay": "", "status": "1", "remark": "",
		}
	case "enable", "disable":
		if input.ID == "" || input.Name != "" || input.ID == "." || input.ID == ".." || strings.ContainsAny(input.ID, "/\\") {
			fail(400, "供应商操作参数无效")
			return
		}
		from, to := "1", "0"
		if input.Action == "enable" {
			from, to = to, from
		}
		var id string
		err = service.DB.QueryRowContext(ctx, "SELECT c.id"+logisticsSupplierJoin+" WHERE c.id = ? AND b.status = ?", input.ID, from).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			fail(409, "后勤供应商不存在或状态已变化，请刷新后重试")
			return
		}
		if err != nil {
			fail(503, "无法核对后勤供应商状态，请重试")
			return
		}
		// SPD updates a whole record. Preserve the current version and hidden fields.
		result, err := s.SPD.DoJSON(r.Context(), login, http.MethodGet, base+"queryById/"+url.PathEscape(id), nil)
		var record map[string]json.RawMessage
		var currentID, status string
		if err != nil || strings.Trim(string(result["code"]), `"`) != "0" ||
			json.Unmarshal(result["data"], &record) != nil || json.Unmarshal(record["id"], &currentID) != nil ||
			currentID != id || json.Unmarshal(record["status"], &status) != nil {
			fail(502, "无法读取原站供应商资料，请重试")
			return
		}
		if status != from {
			fail(409, "供应商状态已变化，请刷新后重试")
			return
		}
		record["status"], _ = json.Marshal(to)
		path, payload = base+"update", record
	default:
		fail(400, "不支持的供应商操作")
		return
	}
	result, err := s.SPD.DoJSON(r.Context(), login, http.MethodPost, path, payload)
	_ = s.Store.Update(cookie.Value, login)
	catalogWriteResult(w, result, err)
}
