package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func permissionTestServer(t *testing.T, db *sql.DB, menus string, upstream http.HandlerFunc) func(string, string, string) *httptest.ResponseRecorder {
	t.Helper()
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/validate":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case menuConfigPath + "getUserMenusByProjectCode/app/operator":
			fmt.Fprintf(w, `{"code":0,"data":%s}`, menus)
		case roleConfigPath + "getCompanyAllRole/h":
			fmt.Fprint(w, `{"code":0,"data":[{"id":"r1","cname":"角色一","flag":"1","version":4,"companyId":"h","kind":"12","roleTemplateId":"template1","other":"keep"},{"id":"r2","cname":"角色二","flag":"1"}]}`)
		default:
			upstream(w, r)
		}
	}))
	t.Cleanup(remote.Close)
	var cfg config.Config
	cfg.SPD.BaseURL = remote.URL
	cfg.SPD.AppCode = "app"
	cfg.SPD.ValidatePath = "/validate"
	cfg.SPD.ValidateMethod = http.MethodGet
	cfg.SPD.TimeoutSeconds = 5
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{
		Username: "operator", Tag: "token", ExpiresAt: time.Now().Add(time.Hour),
		LoginResult: []byte(`{"data":{"userId":"operator","corpId":"h","orgId":"d1"}}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Store: store, SPD: &spd.Client{Config: cfg}, Materials: &materials.Service{DB: db, QueryTimeout: 5 * time.Second}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/user-roles", s.userRoles)
	mux.HandleFunc("POST /api/user-roles/{action}", s.userRoles)
	mux.HandleFunc("GET /api/role-permissions", s.rolePermissions)
	mux.HandleFunc("GET /api/role-permissions/elements", s.rolePermissions)
	mux.HandleFunc("POST /api/role-permissions/{action}", s.rolePermissions)
	return func(method, path, input string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(input))
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		return w
	}
}

func TestUserRolesBatch(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
		CREATE TABLE sys_org (id TEXT, corp_id TEXT, ename TEXT, cname TEXT, code TEXT, flag TEXT, ordinal INT);
		CREATE TABLE sys_user (id TEXT, corp_id TEXT, user_code TEXT, enable_flag INT);
		CREATE TABLE sys_user_org (id TEXT, user_id TEXT, org_id TEXT, corp_id TEXT, ename TEXT, cname TEXT, status TEXT, ordinal INT);
		CREATE TABLE sys_role (id TEXT, company_id TEXT, cname TEXT, code TEXT, remark TEXT, flag TEXT, kind TEXT, version INT);
		CREATE TABLE sys_user_role (user_id TEXT, role_id TEXT);
		INSERT INTO sys_org VALUES ('d1','h','科室一',NULL,'d1','1',1), ('d2','h','科室二',NULL,'d2','1',2), ('d3','other','外部科室',NULL,'d3','1',1);
		INSERT INTO sys_user VALUES ('u1','h','0001',1), ('u2','h','a2',1), ('u3','h','a3',1), ('inactive','h','i1',1), ('foreign','other','x1',1);
		INSERT INTO sys_user_org VALUES
			('1','u1','d1','h','用户一',NULL,'1',1), ('2','u1','d2','h','用户一',NULL,'1',1),
			('3','u2','d2','h','用户二',NULL,'1',2), ('4','u3','d2','h','用户三',NULL,'1',3),
			('5','inactive','d2','h','停用用户',NULL,'0',4), ('6','foreign','d2','h','外部用户',NULL,'1',5);
		INSERT INTO sys_role VALUES ('r1','h','角色一','r1',NULL,'1','12',4), ('r2','h','角色二','r2',NULL,'0','12',1), ('other','other','外部角色','rx',NULL,'1','12',1);
		INSERT INTO sys_user_role VALUES ('u1','r2'), ('u1','r2'), ('u1','existing'), ('u2','r1'), ('u3','other');`)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"existing", "r1"}
	replacing := true
	calls, userOneReads := 0, 0
	request := permissionTestServer(t, db, `[{"directory":"views/permission/corp-user-roles-config.vue"}]`, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case roleConfigPath + "listUserAllRoles/u1":
			userOneReads++
			if replacing {
				fmt.Fprint(w, `{"code":0,"data":[{"id":"existing"},{"id":"r2"}]}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":[{"id":"r1"},{"id":"existing"}]}`)
			}
		case roleConfigPath + "listUserAllRoles/u2":
			fmt.Fprint(w, `{"code":0,"data":[{"id":"r1"}]}`)
		case roleConfigPath + "listUserAllRoles/u3":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case roleConfigPath + "saveUserRoles/u1":
			calls++
			var ids []string
			if json.NewDecoder(r.Body).Decode(&ids) != nil || !reflect.DeepEqual(ids, expected) {
				t.Errorf("save payload %v, want %v", ids, expected)
			}
			fmt.Fprint(w, `{"code":0}`)
		case roleConfigPath + "saveUserRoles/u3":
			fmt.Fprint(w, `{"code":1,"msg":"原站拒绝"}`)
		case roleConfigPath + "saveUserRoles/u2":
			calls++
			var ids []string
			if json.NewDecoder(r.Body).Decode(&ids) != nil || ids == nil || len(ids) != 0 {
				t.Error("clearing roles should send an empty list", ids)
			}
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	context := request("GET", "/api/user-roles", "")
	if context.Code != 200 || !strings.Contains(context.Body.String(), "科室二") ||
		!strings.Contains(context.Body.String(), `"flag":0`) || strings.Contains(context.Body.String(), "外部") {
		t.Fatal(context.Code, context.Body.String())
	}
	rows := request("POST", "/api/user-roles/users", `{"departmentIds":["d1","d2"]}`)
	if rows.Code != 200 || strings.Count(rows.Body.String(), `"id":"u1"`) != 1 ||
		!strings.Contains(rows.Body.String(), `"userCode":"0001","orgName":"科室一","departmentId":"d1","roleIds":["r2"]`) ||
		!strings.Contains(rows.Body.String(), `"id":"u2"`) || strings.Contains(rows.Body.String(), "停用用户") ||
		strings.Contains(rows.Body.String(), "外部") {
		t.Fatal(rows.Code, rows.Body.String())
	}
	rows = request("POST", "/api/user-roles/users", `{"departmentIds":["d2"],"includeInactive":true}`)
	if rows.Code != 200 || !strings.Contains(rows.Body.String(), "停用用户") {
		t.Fatal(rows.Code, rows.Body.String())
	}
	assigned := request("POST", "/api/user-roles/assigned", `{"targets":[{"id":"u1","departmentId":"d1"},{"id":"u1","departmentId":"d2"},{"id":"u2","departmentId":"d2"}]}`)
	if assigned.Code != 200 || strings.TrimSpace(assigned.Body.String()) != `{"r1":1,"r2":1}` {
		t.Fatal(assigned.Code, assigned.Body.String())
	}
	memberships := request("POST", "/api/user-roles/memberships", `{"targets":[{"id":"u1","departmentId":"d1"},{"id":"u1","departmentId":"d2"},{"id":"u2","departmentId":"d2"},{"id":"u3","departmentId":"d2"}]}`)
	if memberships.Code != 200 || userOneReads != 0 ||
		strings.TrimSpace(memberships.Body.String()) != `{"u1":{"roleIds":["r2"]},"u2":{"roleIds":["r1"]},"u3":{"roleIds":[]}}` {
		t.Fatal(memberships.Code, memberships.Body.String(), userOneReads)
	}
	memberships = request("POST", "/api/user-roles/memberships", `{"includeInactive":true,"targets":[{"id":"inactive","departmentId":"d2"}]}`)
	if memberships.Code != 200 || strings.TrimSpace(memberships.Body.String()) != `{"inactive":{"roleIds":[]}}` {
		t.Fatal(memberships.Code, memberships.Body.String())
	}
	memberships = request("POST", "/api/user-roles/memberships", `{"targets":[{"id":"u1","departmentId":"d1"},{"id":"intruder","departmentId":"d2"}]}`)
	if memberships.Code != 409 || userOneReads != 0 {
		t.Fatal(memberships.Code, memberships.Body.String(), userOneReads)
	}
	r := request("POST", "/api/user-roles/save", `{"targets":[{"id":"u1","departmentId":"d1"},{"id":"u1","departmentId":"d2"},{"id":"u2","departmentId":"d2"},{"id":"u3","departmentId":"d2"}],"changes":{"r1":true,"r2":false}}`)
	if r.Code != 200 || calls != 1 ||
		strings.TrimSpace(r.Body.String()) != `[{"id":"u1","status":"saved"},{"id":"u2","status":"unchanged"},{"id":"u3","status":"failed","message":"原站拒绝"}]` {
		t.Fatal(r.Code, r.Body.String(), calls)
	}
	replacing, expected = false, []string{"existing"}
	r = request("POST", "/api/user-roles/save", `{"targets":[{"id":"u1","departmentId":"d1"}],"changes":{"r1":false}}`)
	if r.Code != 200 || calls != 2 {
		t.Fatal(r.Code, r.Body.String(), calls)
	}
	r = request("POST", "/api/user-roles/save", `{"targets":[{"id":"u1","departmentId":"d1"},{"id":"u4","departmentId":"d2"}],"changes":{"r1":false}}`)
	if r.Code != 409 || calls != 2 {
		t.Fatal(r.Code, r.Body.String(), calls)
	}
	r = request("POST", "/api/user-roles/save", `{"targets":[{"id":"u2","departmentId":"d2"}],"changes":{"r1":false}}`)
	if r.Code != 200 || calls != 3 {
		t.Fatal(r.Code, r.Body.String(), calls)
	}
	r = request("GET", "/api/role-permissions", "")
	if r.Code != 403 {
		t.Fatal(r.Code, r.Body.String())
	}
}

func TestRolePermissionsWrites(t *testing.T) {
	menus := `[
		{"id":"module","code":"m","cname":"系统工具","menuLevel":0},
		{"id":"group","code":"g","pcode":"m","cname":"权限","menuLevel":"1"},
		{"id":"menu","code":"p","pcode":"g","cname":"角色权限分配","requireAuth":"1","menuLevel":"2","directory":"views/permission/corp-user-roles-permits.vue"},
		{"id":"menu2","code":"p2","pcode":"g","requireAuth":1,"menuLevel":2},
		{"id":"public","code":"p3","pcode":"g","requireAuth":0,"menuLevel":2}
	]`
	var writes []string
	request := permissionTestServer(t, nil, menus, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case roleConfigPath + "getRoleMenuIds/r1":
			fmt.Fprint(w, `{"code":0,"data":["menu","hidden"]}`)
		case menuConfigPath + "getPageviewElements/menu":
			fmt.Fprint(w, `{"code":0,"data":{"elements":[{"id":"e1","ename":"功能一"},{"id":"e2","ename":"功能二"}]}}`)
		case roleConfigPath + "getRoleMenuElementsPermits/menu/r1":
			fmt.Fprint(w, `{"code":0,"data":{"menuId":"menu","elementIds":["e1","preserved"]}}`)
		case roleConfigPath + "saveRoleMenuPermissions/r1", roleConfigPath + "deleteRoleMenuPermissions/r1":
			var ids []string
			if json.NewDecoder(r.Body).Decode(&ids) != nil || len(ids) != 1 {
				t.Error("invalid menu payload", ids)
			}
			writes = append(writes, strings.Split(r.URL.Path, "/")[4]+" "+strings.Join(ids, ","))
			fmt.Fprint(w, `{"code":0}`)
		case roleConfigPath + "saveMenuPermission/r1":
			var payload struct {
				MenuID string   `json:"menuId"`
				IDs    []string `json:"elementIds"`
			}
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.MenuID != "menu" || !reflect.DeepEqual(payload.IDs, []string{"preserved", "e2"}) {
				t.Error("invalid element payload", payload)
			}
			writes = append(writes, "elements")
			fmt.Fprint(w, `{"code":0}`)
		case roleConfigPath + "updateRole/":
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil {
				t.Error("invalid role payload", payload)
			}
			if payload["id"] == "0" {
				if payload["companyId"] != "h" || payload["kind"] != "12" || payload["cname"] != "新角色" || payload["version"] != float64(0) {
					t.Error("invalid new role payload", payload)
				}
				writes = append(writes, "create")
			} else {
				if payload["other"] != "keep" || payload["version"] != float64(4) || payload["cname"] != "新名称" {
					t.Error("invalid edit payload", payload)
				}
				writes = append(writes, "edit")
			}
			fmt.Fprint(w, `{"code":0,"data":{"id":"r1"}}`)
		case roleConfigPath + "copyRole/":
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["id"] != "r1" || payload["roleTemplateId"] != "template1" || payload["cname"] != "复制角色" || payload["version"] != float64(0) {
				t.Error("invalid copy payload", payload)
			}
			writes = append(writes, "copy")
			fmt.Fprint(w, `{"code":0,"data":{"id":"copy"}}`)
		case roleConfigPath + "deleteRole/":
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["id"] != "r1" || payload["version"] != float64(4) {
				t.Error("invalid delete payload", payload)
			}
			writes = append(writes, "delete")
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	})
	for _, check := range []struct {
		method, endpoint, input, contains string
		code                              int
	}{
		{"GET", "", "", `"menu2"`, 200},
		{"GET", "?roleId=r1", "", `["menu"]`, 200},
		{"GET", "/elements?roleId=r1&menuId=menu", "", "功能一", 200},
		{"POST", "/menus", `{"roleId":"r1","grant":["public"]}`, "范围", 403},
		{"POST", "/menus", `{"roleId":"other","grant":["menu"]}`, "机构", 409},
		{"POST", "/menus", `{"roleId":"r1","grant":["menu2","menu2"],"revoke":["menu"]}`, "true", 200},
		{"POST", "/elements", `{"roleId":"r1","menuId":"menu","grant":["e2"],"revoke":["e1"]}`, "true", 200},
		{"POST", "/edit", `{"roleId":"r1","version":3,"name":"新名称","flag":"1"}`, "已更新", 409},
		{"POST", "/edit", `{"roleId":"r1","version":4,"name":"新名称","flag":"1"}`, "r1", 200},
		{"POST", "/create", `{"name":"新角色","flag":"1"}`, "r1", 200},
		{"POST", "/copy", `{"roleId":"r1","name":"复制角色"}`, "copy", 200},
		{"POST", "/delete", `{"roleId":"r1","version":4}`, "", 200},
	} {
		res := request(check.method, "/api/role-permissions"+check.endpoint, check.input)
		if res.Code != check.code || !strings.Contains(res.Body.String(), check.contains) {
			t.Fatalf("%s %s: %d %s", check.method, check.endpoint, res.Code, res.Body.String())
		}
	}
	if want := []string{"saveRoleMenuPermissions menu2", "deleteRoleMenuPermissions menu", "elements", "edit", "create", "copy", "delete"}; !reflect.DeepEqual(writes, want) {
		t.Fatalf("writes %v, want %v", writes, want)
	}
}
