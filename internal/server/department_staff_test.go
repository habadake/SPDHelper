package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestDepartmentStaff(t *testing.T) {
	const reset = `{"userId":"u1","userCode":"staff1","orgId":"d1"}`
	for _, tc := range []struct {
		name, org, body string
		status          int
		want, writes    string
	}{
		{"list", "admin", "", 200, "二科", ""},
		{"no menu", "admin", reset, 403, "权限", ""},
		{"other department", "d2", reset, 409, "管理范围", ""},
		{"stale code", "admin", strings.Replace(reset, "staff1", "staff2", 1), 409, "账号已变更", ""},
		{"reset", "admin", reset, 200, "mock-password", "reminder reset "},
		{"no reminder", "d1", reset, 200, "mock-password", "reset "},
		{"rejected", "d1", reset, 502, "原站拒绝", "reminder reset "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 10)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/validate":
					fmt.Fprint(w, `{"code":0,"data":[]}`)
				case "/platformService/permission/menuPageviewItemsConfig/getUserMenusByProjectCode/app/operator":
					if tc.name == "no menu" {
						fmt.Fprint(w, `{"code":0,"data":[]}`)
						return
					}
					fmt.Fprint(w, `{"code":"0","data":[{"directory":"views/deptManage/staffMgr.vue"}]}`)
				case "/platformService/sys/config/branchConfigsByComId/h":
					fmt.Fprintf(w, `{"code":0,"data":[{"ename":"equipDepartmentOrgId","val":"admin"},{"ename":"checkUserPassWordDate","val":"%t"}]}`, tc.name != "no reminder")
				case "/platformService/sys/user/branchUserlistByUnit":
					var q struct {
						Page        int
						QueryObject struct{ OrgID string }
					}
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&q) != nil {
						t.Error("bad list request")
						return
					}
					scope := tc.org
					if scope == "admin" {
						scope = ""
						if tc.body != "" {
							scope = "d1"
						}
					}
					if q.QueryObject.OrgID != scope {
						t.Errorf("scope %q, want %q", q.QueryObject.OrgID, scope)
					}
					total := 1
					if scope == "" {
						total = 2
					}
					if q.Page == 2 || scope == "d2" {
						fmt.Fprintf(w, `{"code":0,"data":{"total":%d,"data":[{"userId":"u2","userCode":"staff2","orgId":"d2","orgName":"二科"}]}}`, total)
						return
					}
					fmt.Fprintf(w, `{"code":0,"data":{"total":"%d","data":[{"userId":"u1","userCode":"staff1","orgId":"d1","orgName":"一科","tel":"private"}]}}`, total)
				case "/spdHERPService/sys/userSign/resetLastModified":
					b, _ := io.ReadAll(r.Body)
					if r.Method != "POST" || string(b) != `{"userId":"u1"}` {
						t.Error("wrong reminder request")
					}
					calls <- "reminder "
					fmt.Fprint(w, `{"code":0}`)
				case "/platformService/sys/login/initPassword/staff1":
					if r.Method != "GET" {
						t.Error("wrong reset method")
					}
					calls <- "reset "
					if tc.name == "rejected" {
						fmt.Fprint(w, `{"code":1,"msg":"原站拒绝"}`)
						return
					}
					fmt.Fprint(w, `{"code":"0","data":"mock-password"}`)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer upstream.Close()
			var cfg config.Config
			cfg.SPD.BaseURL = upstream.URL
			cfg.SPD.AppCode = "app"
			cfg.SPD.ValidatePath = "/validate"
			cfg.SPD.ValidateMethod = "GET"
			cfg.SPD.TimeoutSeconds = 5
			store, err := session.New(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour), LoginResult: []byte(fmt.Sprintf(`{"data":{"userId":"operator","corpId":"h","orgId":%q}}`, tc.org))})
			if err != nil {
				t.Fatal(err)
			}
			s := Server{Store: store, SPD: &spd.Client{Config: cfg}}
			method, path := "GET", "/api/department-staff"
			if tc.body != "" {
				method = "POST"
				path += "/reset-password"
			}
			r := httptest.NewRequest(method, path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
			w := httptest.NewRecorder()
			s.departmentStaff(w, r)
			if w.Code != tc.status || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "private") || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			writes := ""
			for len(calls) > 0 {
				writes += <-calls
			}
			if writes != tc.writes {
				t.Fatalf("writes %q, want %q", writes, tc.writes)
			}
		})
	}
}

func TestManagedDepartments(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	_, err = db.Exec(`
 CREATE TABLE hos_operator_stock(hos_id,user_id,stock_id);
 CREATE TABLE stoc_info(hos_id,id,dept_id);
 CREATE TABLE sys_org(corp_id,id,ename,cname,flag);
 INSERT INTO hos_operator_stock VALUES ('h','u',1),('h','u',2),('h','u',3),('h','u',4),('x','u',5);
 INSERT INTO stoc_info VALUES ('h',1,1),('h',2,1),('h',3,2),('h',4,3),('x',5,4);
 INSERT INTO sys_org VALUES ('h',1,'一科','','1'),('h',2,'','二科','1'),('h',3,'停用','','0'),('x',4,'其他医院','','1');`)
	if err != nil {
		t.Fatal(err)
	}
	members := []staffMember{{UserID: "u"}, {UserID: "v"}}
	if err := loadManagedDepartments(t.Context(), db, "h", members); err != nil {
		t.Fatal(err)
	}
	if members[0].ManagedDepartments != "一科、二科" || members[1].ManagedDepartments != "" {
		t.Fatalf("%+v", members)
	}
}
