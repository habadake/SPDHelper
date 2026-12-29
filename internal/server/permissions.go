package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

const (
	userRolesDirectory       = "views/permission/corp-user-roles-config"
	rolePermissionsDirectory = "views/permission/corp-user-roles-permits"
	roleConfigPath           = "/platformService/permission/roleConfig/"
	menuConfigPath           = "/platformService/permission/menuPageviewItemsConfig/"
)

type permissionMenu struct {
	ID          string      `json:"id"`
	Name        string      `json:"cname"`
	Code        string      `json:"code"`
	ParentCode  string      `json:"pcode"`
	Level       json.Number `json:"menuLevel"`
	RequireAuth json.Number `json:"requireAuth"`
	Directory   string      `json:"directory"`
}

type permissionRole struct {
	ID      string          `json:"id"`
	Name    string          `json:"cname"`
	Code    string          `json:"code"`
	Remark  string          `json:"remark"`
	Flag    json.Number     `json:"flag"`
	Kind    json.Number     `json:"kind"`
	Version json.RawMessage `json:"version"`
	source  json.RawMessage
}

type permissionDepartment struct {
	ID   string `json:"id"`
	Name string `json:"ename"`
	Code string `json:"code"`
}

type permissionUser struct {
	ID           string   `json:"id"`
	Name         string   `json:"ename"`
	Code         string   `json:"userCode"`
	OrgName      string   `json:"orgName"`
	DepartmentID string   `json:"departmentId"`
	RoleIDs      []string `json:"roleIds"`
}

type permissionTarget struct {
	ID           string `json:"id"`
	DepartmentID string `json:"departmentId"`
}

type userRoleInput struct {
	Departments     []string           `json:"departmentIds"`
	IncludeInactive bool               `json:"includeInactive"`
	Targets         []permissionTarget `json:"targets"`
	Changes         map[string]bool    `json:"changes"`
}

type permissionScope struct {
	login *spd.Session
	corp  string
	org   string
	menus []permissionMenu
}

func (s *Server) openPermissionScope(w http.ResponseWriter, r *http.Request, directory string) (permissionScope, bool) {
	w.Header().Set("Cache-Control", "no-store")
	login := s.validatedSession(w, r)
	if login == nil {
		return permissionScope{}, false
	}
	var profile struct {
		Data struct {
			UserID string `json:"userId"`
			CorpID string `json:"corpId"`
			OrgID  string `json:"orgId"`
		} `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil ||
		!validPermissionID(profile.Data.UserID) || !validPermissionID(profile.Data.CorpID) {
		permissionError(w, 403, "无法确认当前账号和机构")
		return permissionScope{}, false
	}
	var menus []permissionMenu
	err := s.readOriginalMenus(r.Context(), login, profile.Data.UserID, &menus)
	cookie, _ := r.Cookie(cookieName)
	s.Store.Update(cookie.Value, login)
	if err != nil {
		permissionError(w, 502, err.Error())
		return permissionScope{}, false
	}
	for _, menu := range menus {
		if strings.TrimSuffix(menu.Directory, ".vue") == directory {
			return permissionScope{login, profile.Data.CorpID, profile.Data.OrgID, menus}, true
		}
	}
	permissionError(w, 403, "当前账号没有原站对应菜单的管理权限")
	return permissionScope{}, false
}

func (s *Server) persistPermissionSession(r *http.Request, scope permissionScope) {
	cookie, _ := r.Cookie(cookieName)
	s.Store.Update(cookie.Value, scope.login)
}

func permissionError(w http.ResponseWriter, status int, message string) {
	respond(w, status, map[string]string{"message": message})
}

func decodePermissionInput(w http.ResponseWriter, r *http.Request, input any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") ||
		dec.Decode(input) != nil || dec.Decode(new(any)) != io.EOF {
		permissionError(w, 400, "提交参数无效")
		return false
	}
	return true
}

func validPermissionID(id string) bool {
	return id != "" && id != "." && id != ".." && !strings.ContainsAny(id, "/\\")
}

func (s *Server) companyRoles(ctx context.Context, scope permissionScope) ([]permissionRole, error) {
	var raw []json.RawMessage
	if err := s.staffRequest(ctx, scope.login, roleConfigPath+"getCompanyAllRole/"+url.PathEscape(scope.corp), nil, &raw); err != nil {
		return nil, err
	}
	roles := make([]permissionRole, 0, len(raw))
	for _, item := range raw {
		var role permissionRole
		if json.Unmarshal(item, &role) != nil || !validPermissionID(role.ID) {
			return nil, errors.New("原站角色资料不完整")
		}
		role.source = item
		roles = append(roles, role)
	}
	return roles, nil
}

func (s *Server) userRoles(w http.ResponseWriter, r *http.Request) {
	action := r.PathValue("action")
	if action == "save" {
		// The upstream write replaces the complete role list for one user.
		s.permissionMu.Lock()
		defer s.permissionMu.Unlock()
	}
	scope, ok := s.openPermissionScope(w, r, userRolesDirectory)
	if !ok {
		return
	}
	defer s.persistPermissionSession(r, scope)
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		permissionError(w, 503, "用户角色数据库不可用")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	databaseError := func(err error) {
		log.Printf("用户角色查询失败 (%T)", err)
		permissionError(w, 503, "读取用户角色数据失败，请重试")
	}
	departments, err := readPermissionDepartments(ctx, service.DB, scope.corp)
	if err != nil {
		databaseError(err)
		return
	}
	if r.Method == http.MethodGet {
		roles, err := readPermissionRoles(ctx, service.DB, scope.corp)
		if err != nil {
			databaseError(err)
			return
		}
		respond(w, 200, map[string]any{"departments": departments, "roles": roles, "departmentId": scope.org})
		return
	}

	var input userRoleInput
	if !decodePermissionInput(w, r, &input) {
		return
	}
	switch action {
	case "users":
	case "assigned", "memberships":
		if len(input.Targets) == 0 {
			permissionError(w, 400, "请选择用户")
			return
		}
	case "save":
		if len(input.Targets) == 0 || len(input.Changes) == 0 {
			permissionError(w, 400, "请选择用户并调整角色勾选")
			return
		}
	default:
		permissionError(w, 404, "未找到操作")
		return
	}

	requested := input.Departments
	if action != "users" {
		requested = make([]string, 0, len(input.Targets))
		for _, target := range input.Targets {
			requested = append(requested, target.DepartmentID)
		}
	}
	allowed := make(map[string]bool)
	for _, department := range departments {
		allowed[department.ID] = true
	}
	distinctDepartments := make([]string, 0, len(allowed))
	seenDepartments := make(map[string]bool)
	for _, id := range requested {
		if !allowed[id] {
			permissionError(w, 403, "所选科室超出当前机构的管理范围")
			return
		}
		if !seenDepartments[id] {
			distinctDepartments = append(distinctDepartments, id)
			seenDepartments[id] = true
		}
	}
	userIDs := make([]string, 0, len(input.Targets))
	seenUsers := make(map[string]bool)
	if action != "users" {
		for _, target := range input.Targets {
			if !seenUsers[target.ID] {
				userIDs = append(userIDs, target.ID)
				seenUsers[target.ID] = true
			}
		}
	}
	targets, users, err := readPermissionUsers(ctx, service.DB, scope.corp, distinctDepartments, userIDs, input.IncludeInactive)
	if err != nil {
		databaseError(err)
		return
	}
	if action == "users" {
		respond(w, 200, users)
		return
	}
	for _, target := range input.Targets {
		if !targets[target] {
			permissionError(w, 409, "所选用户已不在对应科室的查询结果中，请刷新")
			return
		}
	}
	if action == "save" {
		s.saveUserRoles(w, r, scope, input)
		return
	}
	roleIDs := make(map[string][]string, len(users))
	for _, user := range users {
		roleIDs[user.ID] = user.RoleIDs
	}
	if action == "memberships" {
		type membership struct {
			RoleIDs []string `json:"roleIds"`
		}
		rows := make(map[string]membership, len(input.Targets))
		for _, target := range input.Targets {
			rows[target.ID] = membership{RoleIDs: roleIDs[target.ID]}
		}
		respond(w, 200, rows)
		return
	}
	counts := make(map[string]int)
	for _, target := range input.Targets {
		for _, id := range roleIDs[target.ID] {
			counts[id]++
		}
		delete(roleIDs, target.ID)
	}
	respond(w, 200, counts)
}

func (s *Server) assignedUserRoles(ctx context.Context, scope permissionScope, userID string) ([]string, error) {
	var assigned []struct {
		ID string `json:"id"`
	}
	if err := s.staffRequest(ctx, scope.login, roleConfigPath+"listUserAllRoles/"+url.PathEscape(userID), nil, &assigned); err != nil {
		return nil, err
	}
	if assigned == nil {
		return nil, errors.New("原站用户角色列表不完整")
	}
	ids := make([]string, 0, len(assigned))
	for _, role := range assigned {
		if !validPermissionID(role.ID) {
			return nil, errors.New("原站用户角色列表不完整")
		}
		ids = append(ids, role.ID)
	}
	return ids, nil
}

func (s *Server) saveUserRoles(w http.ResponseWriter, r *http.Request, scope permissionScope, input userRoleInput) {
	ctx := r.Context()
	roles, err := s.companyRoles(ctx, scope)
	if err != nil {
		permissionError(w, 502, err.Error())
		return
	}
	allowed := make(map[string]bool)
	for _, role := range roles {
		allowed[role.ID] = true
	}
	for id := range input.Changes {
		if !allowed[id] {
			permissionError(w, 409, "所选角色已不在当前机构的角色列表中，请刷新")
			return
		}
	}

	type result struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message,omitempty"`
	}
	results := make([]result, 0, len(input.Targets))
	processed := make(map[string]bool)
	for _, target := range input.Targets {
		if processed[target.ID] {
			continue
		}
		processed[target.ID] = true
		item := result{ID: target.ID, Status: "unchanged"}
		current, err := s.assignedUserRoles(ctx, scope, target.ID)
		if err == nil {
			next := make([]string, 0, len(current)+len(input.Changes))
			seen := make(map[string]bool)
			changed := false
			for _, id := range current {
				seen[id] = true
				if enabled, edited := input.Changes[id]; edited && !enabled {
					changed = true
					continue
				}
				next = append(next, id)
			}
			for _, role := range roles {
				if input.Changes[role.ID] && !seen[role.ID] {
					next = append(next, role.ID)
					seen[role.ID] = true
					changed = true
				}
			}
			if changed {
				path := roleConfigPath + "saveUserRoles/" + url.PathEscape(target.ID)
				err = s.staffRequest(ctx, scope.login, path, next, nil)
				item.Status = "saved"
			}
		}
		if err != nil {
			item.Status, item.Message = "failed", err.Error()
		}
		results = append(results, item)
	}
	respond(w, 200, results)
}
