package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestDepartmentStaffSave(t *testing.T) {
	const create = `{"userCode":"staff2","ename":"乙","branchId":"b1","orgId":"d1","status":"1","userAddress":"a1"}`
	const update = `{"userId":"u1","sourceOrgId":"d1","userCode":"staff1","ename":"甲改","branchId":"b1","orgId":"d1","status":"1"}`
	for _, tc := range []struct {
		name, operatorOrg, body string
		status                  int
		calls                   []string
	}{
		{"create", "admin", create, 200, []string{"insert", "address"}},
		{"edit within own department", "d1", update, 200, []string{"update"}},
		{"deny create outside equipment", "d1", create, 403, nil},
		{"deny account change", "admin", strings.Replace(update, "staff1", "staff9", 1), 409, nil},
		{"deny foreign department", "d2", update, 403, nil},
		{"deny branch transfer outside equipment", "d1", strings.Replace(update, "b1", "b2", 1), 403, nil},
		{"deny mismatched branch", "admin", strings.Replace(create, "b1", "b2", 1), 403, nil},
		{"deny unlisted address", "admin", strings.Replace(create, "a1", "a2", 1), 409, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := make(chan string, 3)
			const user = `{"userId":"u1","userCode":"staff1","orgId":"d1","branchId":"b1","orgName":"一科","ename":"甲","version":9007199254740993,"custom":"keep"}`
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/validate":
					fmt.Fprint(w, `{"code":0,"data":[]}`)
				case "/platformService/permission/menuPageviewItemsConfig/getUserMenusByProjectCode/app/operator":
					fmt.Fprint(w, `{"code":0,"data":[{"directory":"views/deptManage/staffMgr.vue"}]}`)
				case "/platformService/sys/config/branchConfigsByComId/h":
					fmt.Fprint(w, `{"code":0,"data":[{"ename":"equipDepartmentOrgId","val":"admin"}]}`)
				case "/platformService/sys/org/getBranchOrgsByUnitAndUser":
					fmt.Fprint(w, `{"code":0,"data":{"children":[{"id":"h","children":[{"id":"b1","children":[{"id":"d1","label":"一科"}]},{"id":"b2","children":[{"id":"d2","label":"二科"}]}]}]}}`)
				case "/spdHERPService/hosBranchMgr/branchInfo/queryHosBranchList":
					fmt.Fprint(w, `{"code":0,"data":{"data":[{"id":"b1","name":"主院区"},{"id":"b2","name":"分院区"}]}}`)
				case "/platformService/sys/user/branchUserlistByUnit":
					fmt.Fprintf(w, `{"code":0,"data":{"total":2,"data":[%s,{"userId":"u2","userCode":"staff2","orgId":"d1"}]}}`, user)
				case "/spdHERPService/deptMgr/receiveAddr/getReceiveUserAddressList":
					fmt.Fprint(w, `{"code":0,"data":{"addressList":[{"id":"a1","address":"一号楼","countJob":0}]}}`)
				case "/platformService/sys/user/insert", "/platformService/sys/user/update":
					var body map[string]json.RawMessage
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil {
						t.Error("invalid upstream save request")
					}
					if strings.HasSuffix(r.URL.Path, "/insert") {
						calls <- "insert"
						if body["userId"] != nil || string(body["userCode"]) != `"staff2"` || string(body["kind"]) != `"1"` || string(body["branchId"]) != `"b1"` {
							t.Error("wrong insert fields")
						}
					} else {
						calls <- "update"
						if string(body["userId"]) != `"u1"` || string(body["userCode"]) != `"staff1"` || string(body["ename"]) != `"甲改"` ||
							string(body["version"]) != "9007199254740993" || string(body["custom"]) != `"keep"` {
							t.Error("wrong update fields")
						}
					}
					fmt.Fprint(w, `{"code":"0"}`)
				case "/spdHERPService/deptMgr/receiveAddr/saveUserAddressId":
					var body map[string]string
					if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil ||
						!reflect.DeepEqual(body, map[string]string{"userId": "u2", "deptId": "d1", "addressId": "a1"}) {
						t.Error("wrong address write")
					}
					calls <- "address"
					fmt.Fprint(w, `{"code":0}`)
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
			id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour), LoginResult: []byte(fmt.Sprintf(`{"data":{"userId":"operator","corpId":"h","orgId":%q}}`, tc.operatorOrg))})
			if err != nil {
				t.Fatal(err)
			}
			s := Server{Store: store, SPD: &spd.Client{Config: cfg}}
			r := httptest.NewRequest(http.MethodPost, "/api/department-staff", strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
			w := httptest.NewRecorder()
			s.departmentStaff(w, r)
			close(calls)
			var got []string
			for call := range calls {
				got = append(got, call)
			}
			if w.Code != tc.status || !reflect.DeepEqual(got, tc.calls) {
				t.Fatalf("status %d, body %s, calls %v", w.Code, w.Body.String(), got)
			}
		})
	}
}
