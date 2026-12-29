package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestDepartments(t *testing.T) {
	const base = "/spdHERPService/SysOrgConfig/"
	const org = "/platformService/sys/org/"
	type call struct {
		path string
		data map[string]any
	}
	calls := make(chan call, 12)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/validate" {
			fmt.Fprint(w, `{"code":0,"data":[]}`)
			return
		}
		var data map[string]any
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&data) != nil {
			t.Error("invalid request")
			http.Error(w, "bad request", 400)
			return
		}
		calls <- call{r.URL.Path, data}
		switch r.URL.Path {
		case base + "getSysOrg":
			fmt.Fprint(w, `{"code":0,"data":{"ext5":"parent"}}`)
		case org + "getTheOrg":
			fmt.Fprint(w, `{"code":"0","data":{"id":"d","corpId":"h","version":2,"ename":"旧","branchId":"b","ext4":"sub","ordinal":9}}`)
		case org + "update":
			fmt.Fprint(w, `{"code":0,"data":{"id":"d","version":3,"ename":"新"}}`)
		case base + "updateSysOrg":
			if data["ext5"] == nil {
				fmt.Fprint(w, `{"code":1}`)
				return
			}
			fmt.Fprint(w, `{"code":0}`)
		case base + "insertSysOrgChangeLogBatch":
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer upstream.Close()
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.ValidatePath = "/validate"
	cfg.SPD.ValidateMethod = "GET"
	cfg.SPD.TimeoutSeconds = 5
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour), LoginResult: []byte(`{"data":{"corpId":"h","corpKind":"1","corpName":"医院"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	s := Server{Store: store, SPD: &spd.Client{Config: cfg}, Materials: &materials.Service{DB: db, QueryTimeout: time.Second}}
	check := func(body string, status int, contains string) {
		t.Helper()
		method := "POST"
		if body == "" {
			method = "GET"
		}
		r := httptest.NewRequest(method, "/api/departments", strings.NewReader(body))
		r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		s.departments(w, r)
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	next := func(path string) map[string]any {
		t.Helper()
		select {
		case c := <-calls:
			if c.path != path {
				t.Fatalf("got %s want %s", c.path, path)
			}
			return c.data
		default:
			t.Fatalf("missing %s", path)
			return nil
		}
	}
	m.ExpectQuery("FROM sys_org WHERE corp_id").WithArgs("h").WillReturnRows(sqlmock.NewRows(strings.Fields("id name address kind erp remark version")).AddRow("d", "旧", "楼", "4", "002", "unused", 2))
	check("", 200, `"erp":"002","remark":"unused"`)
	check(`{"name":" "}`, 400, "科室名称")
	m.ExpectQuery("FROM hos_branch_info").WithArgs("h").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("b"))
	check(`{"name":"新","kind":"0"}`, 200, "配置同步未确认")
	create := next(org + "update")
	if create["id"] != nil || create["branchId"] != "b" || create["corpId"] != "h" || create["deptKind"] != "0" {
		t.Fatal(create)
	}
	next(base + "updateSysOrg")
	const edit = `{"id":"d","version":2,"name":"新","kind":"5","erp":"002","remark":"备注","address":"地址"}`
	m.ExpectQuery("FROM sys_org WHERE corp_id").WithArgs("h", "d", 2).WillReturnRows(sqlmock.NewRows([]string{"kind"}))
	check(edit, 409, "已变更")
	m.ExpectQuery("FROM sys_org WHERE corp_id").WithArgs("h", "d", 2).WillReturnRows(sqlmock.NewRows([]string{"kind"}).AddRow("0"))
	m.ExpectQuery("SELECT EXISTS").WithArgs("h", "002", "d").WillReturnRows(sqlmock.NewRows([]string{"exists"}).AddRow(false))
	check(edit, 200, `"warning":""`)
	next(base + "getSysOrg")
	next(org + "getTheOrg")
	form := next(org + "update")
	if form["cname"] != "新" || form["ename"] != "新" || form["ordinal"] != float64(9) || form["ext4"] != "sub" || form["deptKind"] != "5" || form["erpCode"] != "002" || form["address"] != "地址" || form["remark"] != "备注" {
		t.Fatal(form)
	}
	if next(base + "updateSysOrg")["ext5"] != "parent" {
		t.Fatal("lost management department")
	}
	log := next(base + "insertSysOrgChangeLogBatch")
	if log["oldForm"].(map[string]any)["ename"] != "旧" || log["newForm"].(map[string]any)["ename"] != "新" || len(calls) != 0 {
		t.Fatal(log)
	}
	if err := m.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
