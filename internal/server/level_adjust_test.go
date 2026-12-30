package server

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestLevelAdjust(t *testing.T) {
	const base = `{"dept":"d","goodsId":"product-1","amount":"-20"`
	const change = `{"id":"A","version":"1","qty":"30","actual":"5.50","remark":"复核"}`
	const manual = `{"charging":"1","changes":[` + change + `]}`
	for _, tc := range []struct {
		name, action, body string
		status             int
	}{
		{"query", "query", `{}`, 200},
		{"invalid charging", "query", `{"charging":"2"}`, 400},
		{"manual", "save", manual, 200},
		{"no menu", "save", manual, 403},
		{"wrong dept", "save", `{"dept":"other","changes":[` + change + `]}`, 403},
		{"stale", "save", strings.Replace(manual, `"version":"1"`, `"version":"0"`, 1), 409},
		{"limited", "save", strings.Replace(manual, "5.50", "31", 1), 409},
		{"negative", "save", strings.Replace(manual, "5.50", "-5", 1), 409},
		{"duplicate", "save", strings.Replace(manual, change, change+","+change, 1), 409},
		{"empty", "save", `{}`, 400},
		{"zero", "preview", strings.Replace(base, "-20", "-0", 1) + "}", 400},
		{"short", "preview", strings.Replace(base, "-20", "-41", 1) + "}", 409},
		{"deduct", "deduct", base + "}", 200},
		{"changed", "deduct", base + "}", 409},
		{"rejected", "save", manual, 502},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := make(chan []map[string]json.RawMessage, 3)
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/validate":
					fmt.Fprint(w, `{"code":0,"data":[]}`)
				case "/platformService/permission/menuPageviewItemsConfig/getUserMenusByProjectCode/app/u":
					if tc.name == "no menu" {
						fmt.Fprint(w, `{"code":0,"data":[]}`)
						return
					}
					fmt.Fprint(w, `{"code":0,"data":[{"directory":"views/storeMgr/stockpile/deptStockPileLevelList.vue"}]}`)
				case "/platformService/sys/config/branchConfigsByComId/h":
					fmt.Fprint(w, `{"code":0,"data":[{"ename":"equipDepartmentOrgId","val":"admin"},{"ename":"pileLevelLimitQty","val":"true"}]}`)
				case levelAdjustPath + "saveStockLevelAdjust":
					var rows []map[string]json.RawMessage
					if json.NewDecoder(r.Body).Decode(&rows) != nil {
						t.Error("bad write")
					}
					writes <- rows
					if tc.name == "rejected" {
						fmt.Fprint(w, `{"code":1,"msg":"拒绝"}`)
						return
					}
					fmt.Fprint(w, `{"code":"0"}`)
				default:
					t.Errorf("unexpected path %s", r.URL.Path)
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
			id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour), LoginResult: []byte(`{"data":{"userId":"u","corpId":"h","orgId":"d"}}`)})
			if err != nil {
				t.Fatal(err)
			}
			s := Server{Store: store, SPD: &spd.Client{Config: cfg},
				Materials: &materials.Service{DB: levelAdjustFixture(t), QueryTimeout: 5 * time.Second}}
			call := func(action, body string, status int) string {
				t.Helper()
				r := httptest.NewRequest("POST", "/api/level-adjust/"+action, strings.NewReader(body))
				r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
				r.Header.Set("Content-Type", "application/json")
				w := httptest.NewRecorder()
				s.levelAdjust(w, r)
				if w.Code != status {
					t.Fatalf("%d %s", w.Code, w.Body.String())
				}
				return w.Body.String()
			}
			body := tc.body
			if tc.action == "deduct" {
				preview := call("preview", body, 200)
				if len(writes) != 0 || !strings.Contains(preview, `"total":"39.75"`) {
					t.Fatal(preview)
				}
				if tc.name == "changed" {
					preview = strings.Replace(preview, `"version":"0"`, `"version":"2"`, 1)
				}
				body = base + `,"confirmed":` + preview + "}"
			}
			got := call(tc.action, body, tc.status)
			if tc.action == "query" && tc.status == 200 {
				var result struct{ Rows []map[string]json.RawMessage }
				if err := json.Unmarshal([]byte(got), &result); err != nil || len(result.Rows) != 4 ||
					string(result.Rows[0]["qty"]) != `"30"` || string(result.Rows[0]["hisBatchId"]) != `"123456789012345678"` {
					t.Fatal(got, err)
				}
			}
			if tc.name != "manual" && tc.name != "deduct" && tc.name != "rejected" {
				if len(writes) != 0 {
					t.Fatal("unexpected write")
				}
				return
			}
			if len(writes) != 1 {
				t.Fatal("expected one request")
			}
			rows := <-writes
			if tc.action == "deduct" {
				if len(rows) != 2 || epcText(rows[0], "id") != "B" || string(rows[0]["newQty"]) != "0.00" || string(rows[1]["newQty"]) != "19.75" || epcText(rows[1], "batchId") != "preserved" {
					t.Fatal("incorrect split or source fields")
				}
			} else if len(rows) != 1 || string(rows[0]["newQty"]) != "5.50" || epcText(rows[0], "remark") != "复核" {
				t.Fatal("incorrect manual change")
			}
		})
	}
}

func levelAdjustFixture(t *testing.T) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
CREATE TABLE hos_stockpile_level(
 id, hos_id, dept_code, dept_name, dept_his_code, goods_id, goods_name, goods_gg,
 manufacturer, version, qty, use_qty, return_qty, price, his_ls_price, unit, pkg_id, unique_code,
 per_qty, batch_code, batch_id, expdt_end_date, his_batch_id, certificate_code, bill_id, p_row_id,
 stoc_id, stockpile_id, goods_type, interface_type, goods_his_code, push_qty, taking_qty, status,
 push_datetime, last_update_datetime, data_type, is_packet, charging, cost_dept_id
);
CREATE TABLE hos_goods_info(id, hos_id, goods_name, goods_gg, made, general_name, icd_code, charging TEXT);
INSERT INTO hos_goods_info VALUES ('product-1','h','耗材名','100%','中国','通用名',NULL,'1');
INSERT INTO hos_stockpile_level(id,hos_id,dept_code,goods_id,goods_name,goods_gg,qty,version,expdt_end_date,batch_id,his_batch_id) VALUES
 ('A','h','d','product-1',NULL,NULL,30,1,'2027-02-01 00:00:00.000','preserved',123456789012345678),
 ('B','h','d','product-1','耗材名','100%',9.75,0,'2027-01-01',NULL,NULL),
 ('X','h','d','product-10','别名','100mm',99,1,'2025-01-01',NULL,NULL),
 ('Z','h','d','product-1','库存为零','100%',0,0,NULL,NULL,NULL),
 ('Q','h','other','product-1','科室外','100%',90,0,NULL,NULL,NULL),
 ('R','other','d','product-1','机构外','100%',90,0,NULL,NULL,NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestReadLevelAdjustFilters(t *testing.T) {
	db := levelAdjustFixture(t)
	for _, tc := range []struct{ word, zero, charging, ids string }{
		{"PRODUCT-1", "", "", "ABXZ"},
		{"材名", "", "", "AB"},
		{"%", "", "", "ABZ"},
		{"100", "0", "", "ABX"},
		{"", "1", "", "Z"},
		{"100", "0", "1", "AB"},
		{"100", "0", "0", "X"},
		{"", "1", "0", ""},
	} {
		page, err := readLevelAdjust(t.Context(), db, "h", levelAdjustRequest{
			Dept: "d", Keyword: tc.word, Zero: tc.zero, Charging: tc.charging,
		}, false)
		if err != nil {
			t.Fatal(err)
		}
		var ids strings.Builder
		for _, row := range page.Rows {
			ids.WriteString(epcText(row, "id"))
		}
		if ids.String() != tc.ids {
			t.Fatalf("keyword %q, zero %q, charging %q, matching IDs %q, want %q", tc.word, tc.zero, tc.charging, ids.String(), tc.ids)
		}
	}
}

func TestDeductionOrderAndBalance(t *testing.T) {
	var page levelAdjustPage
	if err := json.Unmarshal([]byte(`{"data":[
 {"id":"C","qty":5},{"id":"B","qty":1.10,"expdtEndDate":"2026-01-01"},
 {"id":"A","qty":1.15,"expdtEndDate":"2026-01-01"},{"id":"D","qty":-1}
 ]}`), &page); err != nil {
		t.Fatal(err)
	}
	plan, err := planLevelDeduction(page, "-2.30")
	if err != nil || plan.Total != "6.25" || plan.Remaining != "3.95" || len(plan.Items) != 3 || plan.Items[0].ID != "A" || plan.Items[2].ID != "C" || plan.Items[2].Actual != "4.95" {
		t.Fatal(plan, err)
	}
}
