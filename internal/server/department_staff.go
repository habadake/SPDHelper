package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"nimaime/spdhelper/internal/spd"
)

type staffMember struct {
	UserID  string `json:"userId"`
	Code    string `json:"userCode"`
	Name    string `json:"ename"`
	OrgID   string `json:"orgId"`
	OrgName string `json:"orgName"`
	Job     string `json:"job"`
	source  json.RawMessage
}

type staffTarget struct {
	UserID string `json:"userId"`
	Code   string `json:"userCode"`
	OrgID  string `json:"orgId"`
}

func (s *Server) hasOriginalMenu(ctx context.Context, login *spd.Session, userID, directory string) (bool, error) {
	var menus []struct {
		Directory string `json:"directory"`
	}
	err := s.readOriginalMenus(ctx, login, userID, &menus)
	if err != nil {
		return false, err
	}
	for _, menu := range menus {
		if strings.TrimSuffix(menu.Directory, ".vue") == directory {
			return true, nil
		}
	}
	return false, nil
}

func (s *Server) readOriginalMenus(ctx context.Context, login *spd.Session, userID string, menus any) error {
	path := "/platformService/permission/menuPageviewItemsConfig/getUserMenusByProjectCode/" + url.PathEscape(s.SPD.Config.SPD.AppCode) + "/" + url.PathEscape(userID)
	result, err := s.SPD.DoJSON(ctx, login, http.MethodGet, path, nil)
	if err != nil || strings.Trim(string(result["code"]), `"`) != "0" || json.Unmarshal(result["data"], menus) != nil {
		return errors.New("无法核对原站菜单权限")
	}
	return nil
}

func (s *Server) staffList(ctx context.Context, login *spd.Session, orgID *string) ([]staffMember, error) {
	rows := []staffMember{}
	for page := 1; ; page++ {
		query := map[string]any{
			"queryObject": map[string]any{"ename": "", "orgId": orgID},
			"orderBy":     "", "page": page, "rows": 500, "menuUrl": "staffMgr",
			"operationName": "科室人员管理查询", "menuVue": "views/deptManage/staffMgr.vue",
		}
		result, err := s.SPD.DoJSON(ctx, login, http.MethodPost, "/platformService/sys/user/branchUserlistByUnit", query)
		var data struct {
			Rows  []json.RawMessage `json:"data"`
			Total json.Number       `json:"total"`
		}
		if err != nil || strings.Trim(string(result["code"]), `"`) != "0" || json.Unmarshal(result["data"], &data) != nil {
			return nil, errors.New("读取原站科室人员失败，请刷新重试")
		}
		total, err := data.Total.Int64()
		if err != nil || total < 0 || len(data.Rows) == 0 && int64(len(rows)) < total {
			return nil, errors.New("原站人员列表不完整，请刷新重试")
		}
		for _, raw := range data.Rows {
			var row staffMember
			if json.Unmarshal(raw, &row) != nil {
				return nil, errors.New("读取原站科室人员失败，请刷新重试")
			}
			if orgID != nil && row.OrgID != *orgID {
				return nil, errors.New("原站返回的人员与查询科室不匹配，请刷新核对")
			}
			row.source = raw
			rows = append(rows, row)
		}
		if int64(len(rows)) >= total {
			return rows, nil
		}
	}
}

func (s *Server) departmentStaff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	defer s.Store.Update(cookie.Value, login)
	fail := func(status int, msg string) { respond(w, status, map[string]string{"message": msg}) }
	var profile struct {
		Data struct {
			UserID string `json:"userId"`
			CorpID string `json:"corpId"`
			OrgID  string `json:"orgId"`
		} `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.UserID == "" || profile.Data.CorpID == "" || profile.Data.OrgID == "" {
		fail(403, "无法确认登录机构和科室")
		return
	}
	var target staffTarget
	reset := r.URL.Path == "/api/department-staff/reset-password"
	if reset {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		dec.DisallowUnknownFields()
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") ||
			dec.Decode(&target) != nil || dec.Decode(new(any)) != io.EOF ||
			target.UserID == "" || target.Code == "" || target.Code == "." || target.Code == ".." ||
			strings.ContainsAny(target.Code, "/\\") {
			fail(400, "重置密码参数无效")
			return
		}
	}
	ctx := r.Context()
	allowed, err := s.hasOriginalMenu(ctx, login, profile.Data.UserID, "views/deptManage/staffMgr")
	if err != nil {
		fail(502, err.Error())
		return
	}
	if !allowed {
		fail(403, "当前账号没有原站科室人员管理权限")
		return
	}
	config, err := branchConfigs(ctx, s.SPD, login, url.PathEscape(profile.Data.CorpID))
	if err != nil {
		fail(502, "无法读取原站科室人员配置")
		return
	}
	crossDepartment := profile.Data.OrgID == config["equipDepartmentOrgId"]
	if !reset && (r.Method == http.MethodPost || r.URL.Path != "/api/department-staff") {
		s.staffEditor(w, r, login, profile.Data.CorpID, profile.Data.OrgID, crossDepartment, config)
		return
	}
	// Match staffMgr: only the equipment department can query across departments.
	var scope *string
	if !crossDepartment {
		scope = &profile.Data.OrgID
	} else if reset && target.OrgID != "" {
		scope = &target.OrgID
	}
	rows, err := s.staffList(ctx, login, scope)
	if err != nil {
		fail(502, err.Error())
		return
	}
	if !reset {
		respond(w, 200, map[string]any{"rows": rows, "canAdd": crossDepartment})
		return
	}
	// Recheck the account against the current upstream list before either write.
	for _, member := range rows {
		if member.UserID == target.UserID && member.Code == target.Code && member.OrgID == target.OrgID {
			s.resetStaffPassword(w, r, login, member, config["checkUserPassWordDate"] == "true")
			return
		}
	}
	fail(409, "人员不在当前可管理范围内或账号已变更，请刷新核对")
}

func (s *Server) resetStaffPassword(w http.ResponseWriter, r *http.Request, login *spd.Session, member staffMember, updateReminder bool) {
	warning := ""
	if updateReminder {
		result, err := s.SPD.DoJSON(r.Context(), login, http.MethodPost, "/spdHERPService/sys/userSign/resetLastModified", map[string]string{"userId": member.UserID})
		if err != nil || strings.Trim(string(result["code"]), `"`) != "0" {
			warning = "密码提醒时间更新未确认，请在原站核对。"
		}
	}
	result, err := s.SPD.DoJSON(r.Context(), login, http.MethodGet, "/platformService/sys/login/initPassword/"+url.PathEscape(member.Code), nil)
	if err == nil && strings.Trim(string(result["code"]), `"`) == "0" {
		// Preserve leading zeros in text passwords and accept numeric responses.
		var password string
		if json.Unmarshal(result["data"], &password) != nil {
			var number json.Number
			if json.Unmarshal(result["data"], &number) == nil {
				password = number.String()
			}
		}
		if password != "" {
			respond(w, 200, map[string]string{"password": password, "warning": warning})
			return
		}
	}
	msg := "重置结果未确认，请在原站核对"
	var detail string
	if err == nil && strings.Trim(string(result["code"]), `"`) != "0" && json.Unmarshal(result["msg"], &detail) == nil && detail != "" {
		msg = "重置失败：" + detail
	}
	respond(w, 502, map[string]string{"message": msg})
}
