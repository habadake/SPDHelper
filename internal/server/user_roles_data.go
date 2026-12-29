package server

import (
	"context"
	"database/sql"
	"slices"
	"strconv"
	"strings"
)

func readPermissionDepartments(ctx context.Context, db *sql.DB, corp string) ([]permissionDepartment, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(NULLIF(ename,''),cname,''), COALESCE(code,'')
		FROM sys_org WHERE corp_id=? AND id<>? AND flag='1'
		ORDER BY COALESCE(ordinal,2147483647), id`, corp, corp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	departments := []permissionDepartment{}
	for rows.Next() {
		var department permissionDepartment
		if err := rows.Scan(&department.ID, &department.Name, &department.Code); err != nil {
			return nil, err
		}
		departments = append(departments, department)
	}
	return departments, rows.Err()
}

func readPermissionRoles(ctx context.Context, db *sql.DB, corp string) ([]permissionRole, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, COALESCE(cname,''), COALESCE(code,''),
		COALESCE(remark,''), COALESCE(NULLIF(flag,''),'0'), COALESCE(NULLIF(kind,''),'0'), COALESCE(version,0)
		FROM sys_role WHERE company_id=? ORDER BY cname, id`, corp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	roles := []permissionRole{}
	for rows.Next() {
		var role permissionRole
		var version int64
		if err := rows.Scan(&role.ID, &role.Name, &role.Code, &role.Remark, &role.Flag, &role.Kind, &version); err != nil {
			return nil, err
		}
		role.Version = strconv.AppendInt(nil, version, 10)
		roles = append(roles, role)
	}
	return roles, rows.Err()
}

func readPermissionUsers(ctx context.Context, db *sql.DB, corp string, departments, userIDs []string, inactive bool) (map[permissionTarget]bool, []permissionUser, error) {
	targets := make(map[permissionTarget]bool)
	users := []permissionUser{}
	if len(departments) == 0 {
		return targets, users, nil
	}
	args := []any{corp, corp}
	for _, id := range departments {
		args = append(args, id)
	}
	query := `SELECT u.id, COALESCE(NULLIF(uo.ename,''),uo.cname,''), COALESCE(u.user_code,''),
		COALESCE(NULLIF(o.ename,''),o.cname,''), o.id, COALESCE(sr.id,'')
		FROM sys_org o
		JOIN sys_user_org uo ON uo.org_id=o.id AND uo.corp_id=o.corp_id
		JOIN sys_user u ON u.id=uo.user_id AND u.corp_id=o.corp_id
		LEFT JOIN sys_user_role ur ON ur.user_id=u.id
		LEFT JOIN sys_role sr ON sr.id=ur.role_id AND sr.company_id=o.corp_id
		WHERE o.corp_id=? AND o.id<>? AND o.flag='1' AND o.id IN (?` +
		strings.Repeat(",?", len(departments)-1) + ")"
	if !inactive {
		query += " AND u.enable_flag=1 AND uo.status='1'"
	}
	if len(userIDs) > 0 {
		query += " AND u.id IN (?" + strings.Repeat(",?", len(userIDs)-1) + ")"
		for _, id := range userIDs {
			args = append(args, id)
		}
	}
	query += " ORDER BY COALESCE(o.ordinal,2147483647), o.id, COALESCE(uo.ordinal,2147483647), u.user_code, uo.id, sr.id"
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	userIndex := make(map[string]int)
	for rows.Next() {
		var user permissionUser
		var roleID string
		if err := rows.Scan(&user.ID, &user.Name, &user.Code, &user.OrgName, &user.DepartmentID, &roleID); err != nil {
			return nil, nil, err
		}
		targets[permissionTarget{user.ID, user.DepartmentID}] = true
		index, exists := userIndex[user.ID]
		if !exists {
			index = len(users)
			userIndex[user.ID] = index
			user.RoleIDs = []string{}
			users = append(users, user)
		}
		if roleID != "" && !slices.Contains(users[index].RoleIDs, roleID) {
			users[index].RoleIDs = append(users[index].RoleIDs, roleID)
		}
	}
	return targets, users, rows.Err()
}
