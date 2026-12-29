package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
	"unicode/utf8"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

type departmentRecord struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
	Kind    string `json:"kind"`
	ERP     string `json:"erp"`
	Remark  string `json:"remark"`
	Version *int   `json:"version"`
}

type departmentCorp struct {
	ID   string          `json:"corpId"`
	Name string          `json:"corpName"`
	Kind json.RawMessage `json:"corpKind"`
}

func readDepartments(ctx context.Context, db *sql.DB, corp string) ([]departmentRecord, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(NULLIF(ename,''),cname,''), COALESCE(address,''),
 COALESCE(dept_kind,''), COALESCE(erp_code,''), COALESCE(remark,''), version
 FROM sys_org WHERE corp_id=? AND flag='1' ORDER BY COALESCE(ordinal,2147483647),id`, corp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []departmentRecord{}
	for rows.Next() {
		var d departmentRecord
		if err := rows.Scan(&d.ID, &d.Name, &d.Address, &d.Kind, &d.ERP, &d.Remark, &d.Version); err != nil {
			return nil, err
		}
		result = append(result, d)
	}
	return result, rows.Err()
}

func (s *Server) departments(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	fail := func(status int, msg string) { respond(w, status, map[string]string{"message": msg}) }
	var profile struct {
		Data departmentCorp `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.ID == "" {
		fail(403, "无法确认当前登录机构")
		return
	}
	corp := profile.Data
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		fail(503, "科室数据库不可用")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	if r.Method == http.MethodGet {
		rows, err := readDepartments(ctx, service.DB, corp.ID)
		if err != nil {
			fail(503, "读取科室列表失败，请刷新重试")
			return
		}
		respond(w, 200, map[string]any{"rows": rows})
		return
	}
	var d departmentRecord
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
	dec.DisallowUnknownFields()
	if dec.Decode(&d) != nil || dec.Decode(new(any)) != io.EOF || (d.ID == "") != (d.Version == nil) {
		fail(400, "科室参数无效")
		return
	}
	d.Name = strings.TrimSpace(d.Name)
	d.ERP = strings.TrimSpace(d.ERP)
	if d.Name == "" || utf8.RuneCountInString(d.Name) > 36 || utf8.RuneCountInString(d.Address) > 36 || utf8.RuneCountInString(d.ERP) > 128 || utf8.RuneCountInString(d.Remark) > 128 {
		fail(400, "请填写科室名称并检查各字段长度")
		return
	}
	var branch, kind string
	if d.ID == "" {
		// The original form requires a branch. Only infer it for a single-branch hospital.
		if err := service.DB.QueryRowContext(ctx, "SELECT MIN(id) FROM hos_branch_info WHERE hos_id=? HAVING COUNT(*)=1", corp.ID).Scan(&branch); err != nil {
			fail(409, "无法确定唯一院区，请在原站新增科室")
			return
		}
	} else {
		err := service.DB.QueryRowContext(ctx, `SELECT COALESCE(dept_kind,'') FROM sys_org WHERE corp_id=? AND flag='1' AND id=? AND version=?`, corp.ID, d.ID, *d.Version).Scan(&kind)
		if errors.Is(err, sql.ErrNoRows) {
			fail(409, "科室已变更，请刷新后重新编辑")
			return
		}
		if err != nil {
			fail(503, "核对科室失败")
			return
		}
	}
	switch d.Kind {
	case "0", "1", "2", "3", "4", "5":
	default:
		if d.Kind == "" || d.Kind != kind {
			fail(400, "请选择有效的科室类型")
			return
		}
	}
	if d.ERP != "" {
		var duplicate bool
		if err := service.DB.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sys_org WHERE corp_id=? AND flag='1' AND erp_code=? AND id<>?)
 AND NOT EXISTS(SELECT 1 FROM sys_config WHERE ename='orgErpCanSame' AND val='true')`, corp.ID, d.ERP, d.ID).Scan(&duplicate); err != nil {
			fail(503, "核对 ERP 编码失败")
			return
		}
		if duplicate {
			fail(409, "ERP 编码已被其他科室使用")
			return
		}
	}
	cookie, _ := r.Cookie(cookieName)
	defer s.Store.Update(cookie.Value, login)
	warning, err := s.saveDepartment(r.Context(), login, corp, d, branch)
	if err != nil {
		fail(502, err.Error())
		return
	}
	respond(w, 200, map[string]string{"warning": warning})
}

func (s *Server) saveDepartment(ctx context.Context, login *spd.Session, corp departmentCorp, d departmentRecord, branch string) (string, error) {
	const sys = "/spdHERPService/SysOrgConfig/"
	const org = "/platformService/sys/org/"
	post := func(path string, body any, dest any) error {
		result, err := s.SPD.DoJSON(ctx, login, http.MethodPost, path, body)
		if err != nil || len(result["code"]) == 0 {
			return errors.New("原站请求结果不明，请刷新核对后再操作")
		}
		if strings.Trim(string(result["code"]), `"`) != "0" {
			var msg string
			_ = json.Unmarshal(result["msg"], &msg)
			var validation struct {
				Fields []struct{ Message string } `json:"fieldErrors"`
			}
			if json.Unmarshal(result["validateErrors"], &validation) == nil && len(validation.Fields) > 0 {
				msg = validation.Fields[0].Message
			}
			if msg == "" {
				msg = "原站未确认操作成功"
			}
			return errors.New(msg)
		}
		if dest != nil {
			return json.Unmarshal(result["data"], dest)
		}
		return nil
	}
	var form map[string]any
	var old map[string]any
	var managed any
	if d.ID == "" {
		form = map[string]any{"id": nil, "branchId": branch, "pid": "/"}
	} else {
		key := map[string]string{"id": d.ID}
		var config map[string]any
		if post(sys+"getSysOrg", key, &config) != nil || post(org+"getTheOrg", key, &form) != nil {
			return "", errors.New("读取原站科室资料失败，请刷新重试")
		}
		if form["id"] != d.ID || form["corpId"] != corp.ID || fmt.Sprint(form["version"]) != fmt.Sprint(*d.Version) {
			return "", errors.New("无法核对原站科室资料或版本已变更，请刷新重试")
		}
		managed = config["ext5"]
		old = maps.Clone(form)
		old["ext5"] = managed
	}
	setCorp := func(record map[string]any) {
		record["corpId"] = corp.ID
		if corp.Name != "" {
			record["corpName"] = corp.Name
		}
		if len(corp.Kind) > 0 {
			record["corpKind"] = corp.Kind
		}
	}
	setCorp(form)
	form["ename"], form["cname"] = d.Name, d.Name
	form["address"], form["deptKind"], form["erpCode"], form["remark"] = d.Address, d.Kind, d.ERP, d.Remark
	if form["contactWay"] == "" {
		form["contactWay"] = nil
	}
	var saved map[string]any
	if err := post(org+"update", form, &saved); err != nil {
		return "", err
	}
	id, _ := saved["id"].(string)
	if id == "" || d.ID != "" && id != d.ID {
		return "原站已返回成功，但无法核对科室 ID，请在原站核对配置。", nil
	}
	setCorp(saved)
	saved["ext5"] = managed
	if post(sys+"updateSysOrg", saved, nil) != nil {
		return "科室已保存，配置同步未确认，请在原站核对。", nil
	}
	if old != nil && post(sys+"insertSysOrgChangeLogBatch", map[string]any{"oldForm": old, "newForm": saved}, nil) != nil {
		return "科室已保存，变更日志写入未确认，请在原站核对。", nil
	}
	return "", nil
}
