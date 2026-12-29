package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
)

type rolePermissionInput struct {
	RoleID  string          `json:"roleId"`
	MenuID  string          `json:"menuId"`
	Grant   []string        `json:"grant"`
	Revoke  []string        `json:"revoke"`
	Name    string          `json:"name"`
	Code    string          `json:"code"`
	Remark  string          `json:"remark"`
	Flag    string          `json:"flag"`
	Version json.RawMessage `json:"version"`
}

type permissionElement struct {
	ID     string `json:"id"`
	Name   string `json:"ename"`
	Code   string `json:"code"`
	Remark string `json:"remark"`
}

func assignableMenus(menus []permissionMenu) []permissionMenu {
	// The original page displays authenticated leaves in the operator's menu tree.
	byCode := make(map[string]permissionMenu)
	for _, menu := range menus {
		byCode[menu.Code] = menu
	}
	out := []permissionMenu{}
	for _, menu := range menus {
		group := byCode[menu.ParentCode]
		module := byCode[group.ParentCode]
		if menu.Level == "2" && menu.RequireAuth == "1" && validPermissionID(menu.ID) &&
			group.Level == "1" && module.Level == "0" {
			out = append(out, menu)
		}
	}
	return out
}

func (s *Server) rolePermissions(w http.ResponseWriter, r *http.Request) {
	writing := r.Method == http.MethodPost
	if writing {
		s.permissionMu.Lock()
		defer s.permissionMu.Unlock()
	}
	scope, ok := s.openPermissionScope(w, r, rolePermissionsDirectory)
	if !ok {
		return
	}
	defer s.persistPermissionSession(r, scope)
	ctx := r.Context()
	action := r.PathValue("action")
	input := rolePermissionInput{RoleID: r.URL.Query().Get("roleId"), MenuID: r.URL.Query().Get("menuId")}
	if writing && !decodePermissionInput(w, r, &input) {
		return
	}
	roles, err := s.companyRoles(ctx, scope)
	if err != nil {
		permissionError(w, 502, err.Error())
		return
	}
	menus := assignableMenus(scope.menus)
	if !writing && r.URL.Path == "/api/role-permissions" && input.RoleID == "" {
		groups := []permissionMenu{}
		for _, menu := range scope.menus {
			if menu.Level == "0" || menu.Level == "1" {
				groups = append(groups, menu)
			}
		}
		respond(w, 200, map[string]any{"roles": roles, "menus": menus, "groups": groups})
		return
	}

	var role permissionRole
	for _, candidate := range roles {
		if candidate.ID == input.RoleID {
			role = candidate
			break
		}
	}
	if role.ID == "" && action != "create" {
		permissionError(w, 409, "角色已不在当前机构的角色列表中，请刷新")
		return
	}
	allowed := make(map[string]bool)
	for _, menu := range menus {
		allowed[menu.ID] = true
	}
	if !writing {
		if r.URL.Path == "/api/role-permissions/elements" {
			if !allowed[input.MenuID] {
				permissionError(w, 403, "菜单超出当前账号的分配范围")
				return
			}
			elements, selected, err := s.roleElements(ctx, scope, role.ID, input.MenuID)
			if err != nil {
				permissionError(w, 502, err.Error())
				return
			}
			respond(w, 200, map[string]any{"elements": elements, "selected": selected})
			return
		}
		ids := []string{}
		err := s.staffRequest(ctx, scope.login, roleConfigPath+"getRoleMenuIds/"+url.PathEscape(role.ID), nil, &ids)
		if err != nil {
			permissionError(w, 502, err.Error())
			return
		}
		visible := []string{}
		for _, id := range ids {
			if allowed[id] {
				visible = append(visible, id)
			}
		}
		respond(w, 200, visible)
		return
	}

	switch action {
	case "create", "edit", "copy", "delete":
		s.changePermissionRole(w, r, scope, role, input)
	case "menus":
		grant, revoke, ok := permissionDelta(input, allowed)
		if !ok {
			permissionError(w, 403, "菜单超出当前账号的分配范围，或重复分配和回收同一菜单")
			return
		}
		if len(grant) > 0 {
			err = s.staffRequest(ctx, scope.login, roleConfigPath+"saveRoleMenuPermissions/"+url.PathEscape(role.ID), grant, nil)
		}
		if err == nil && len(revoke) > 0 {
			err = s.staffRequest(ctx, scope.login, roleConfigPath+"deleteRoleMenuPermissions/"+url.PathEscape(role.ID), revoke, nil)
			if err != nil && len(grant) > 0 {
				err = errors.New("菜单分配已保存，回收结果需核对：" + err.Error())
			}
		}
	case "elements":
		if !allowed[input.MenuID] {
			permissionError(w, 403, "菜单超出当前账号的分配范围")
			return
		}
		err = s.saveRoleElements(ctx, scope, role.ID, input)
	default:
		permissionError(w, 404, "未找到操作")
		return
	}
	if action == "menus" || action == "elements" {
		if err != nil {
			permissionError(w, 502, err.Error())
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
	}
}

func permissionDelta(input rolePermissionInput, allowed map[string]bool) (grant, revoke []string, ok bool) {
	granted, revoked := make(map[string]bool), make(map[string]bool)
	for _, id := range input.Grant {
		if !allowed[id] {
			return nil, nil, false
		}
		if !granted[id] {
			grant = append(grant, id)
			granted[id] = true
		}
	}
	for _, id := range input.Revoke {
		if !allowed[id] || granted[id] {
			return nil, nil, false
		}
		if !revoked[id] {
			revoke = append(revoke, id)
			revoked[id] = true
		}
	}
	return grant, revoke, true
}

func (s *Server) roleElements(ctx context.Context, scope permissionScope, roleID, menuID string) ([]permissionElement, []string, error) {
	var definition struct {
		Elements []permissionElement `json:"elements"`
	}
	var permits struct {
		ElementIDs []string `json:"elementIds"`
	}
	menuPath := url.PathEscape(menuID)
	if err := s.staffRequest(ctx, scope.login, menuConfigPath+"getPageviewElements/"+menuPath, nil, &definition); err != nil {
		return nil, nil, err
	}
	path := roleConfigPath + "getRoleMenuElementsPermits/" + menuPath + "/" + url.PathEscape(roleID)
	if err := s.staffRequest(ctx, scope.login, path, nil, &permits); err != nil {
		return nil, nil, err
	}
	return definition.Elements, permits.ElementIDs, nil
}

func (s *Server) saveRoleElements(ctx context.Context, scope permissionScope, roleID string, input rolePermissionInput) error {
	elements, selected, err := s.roleElements(ctx, scope, roleID, input.MenuID)
	if err != nil {
		return err
	}
	allowed := make(map[string]bool)
	for _, element := range elements {
		if validPermissionID(element.ID) {
			allowed[element.ID] = true
		}
	}
	grant, revoke, ok := permissionDelta(input, allowed)
	if !ok {
		return errors.New("功能权限已变更或超出当前菜单范围，请刷新")
	}
	removed, present := make(map[string]bool), make(map[string]bool)
	for _, id := range revoke {
		removed[id] = true
	}
	next := make([]string, 0, len(selected)+len(grant))
	for _, id := range selected {
		if !removed[id] {
			next = append(next, id)
			present[id] = true
		}
	}
	changed := len(next) != len(selected)
	for _, id := range grant {
		if !present[id] {
			next = append(next, id)
			changed = true
		}
	}
	if !changed {
		return nil
	}
	path := roleConfigPath + "saveMenuPermission/" + url.PathEscape(roleID)
	return s.staffRequest(ctx, scope.login, path, map[string]any{"menuId": input.MenuID, "elementIds": next}, nil)
}

func (s *Server) changePermissionRole(w http.ResponseWriter, r *http.Request, scope permissionScope, role permissionRole, input rolePermissionInput) {
	action := r.PathValue("action")
	input.Name = strings.TrimSpace(input.Name)
	if action != "delete" && input.Name == "" {
		permissionError(w, 400, "请输入角色名称")
		return
	}
	version := string(role.Version)
	if version == "" {
		version = "null"
	}
	if (action == "edit" || action == "delete") && string(input.Version) != version {
		permissionError(w, 409, "角色资料已更新，请刷新后重试")
		return
	}
	var payload map[string]any
	path := roleConfigPath + "updateRole/"
	switch action {
	case "create":
		payload = map[string]any{"id": "0", "companyId": scope.corp, "kind": "12", "roleTemplateId": "", "version": 0}
	case "copy", "edit", "delete":
		// Retain the original role fields and version on edits and deletions.
		var source map[string]json.RawMessage
		if json.Unmarshal(role.source, &source) != nil {
			permissionError(w, 502, "原站角色资料不完整")
			return
		}
		payload = make(map[string]any)
		if action == "copy" {
			path = roleConfigPath + "copyRole/"
			for _, field := range []string{"id", "code", "companyId", "kind", "roleTemplateId", "flag"} {
				if value, exists := source[field]; exists {
					payload[field] = value
				}
			}
			payload["version"] = 0
		} else {
			for field, value := range source {
				payload[field] = value
			}
		}
	}
	switch action {
	case "delete":
		path = roleConfigPath + "deleteRole/"
	case "copy":
		payload["cname"], payload["remark"] = input.Name, input.Remark
	default:
		if input.Flag != "0" && input.Flag != "1" {
			permissionError(w, 400, "请选择角色状态")
			return
		}
		payload["cname"], payload["remark"], payload["code"], payload["flag"] = input.Name, input.Remark, input.Code, input.Flag
	}
	var saved struct {
		ID string `json:"id"`
	}
	var output any
	if action != "delete" {
		output = &saved
	}
	if err := s.staffRequest(r.Context(), scope.login, path, payload, output); err != nil {
		permissionError(w, 502, err.Error())
		return
	}
	respond(w, 200, saved)
}
