package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestMaterialChangeFiltersOnlyBinaryValues(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	selected := []changeSelection{
		{Selection: deptimport.Selection{SPDID: "1", SupplierID: "p"}},
		{Selection: deptimport.Selection{SPDID: "2", SupplierID: "p"}},
		{Selection: deptimport.Selection{SPDID: "1", SupplierID: "p"}},
	}
	columns := []string{"id", "spd_id", "prov_id", "name", "gg", "old", "pur_mode", "unit", "supplier", "manufacturer", "price", "certificate", "mi_gg", "mi_type", "field_code3"}
	for _, operation := range []string{"charge-on", "his-manual", "stock-off"} {
		mock.ExpectQuery(`SELECT h.id,CAST`).WithArgs(deptimport.CorpID, "1", "p", "2", "p").WillReturnRows(sqlmock.NewRows(columns).
			AddRow("h00a2|hosGood-1", "1", "p", "材料1", "规格", "1", "10", "个", "供应商", "厂家", 10, "证号", nil, nil, nil).
			AddRow("h00a2|hosGood-2", "2", "p", "材料2", "规格", "0", "20", "个", "供应商", "厂家", 20, "证号", nil, nil, nil))
		goods, skipped, err := loadChangeGoods(context.Background(), db, selected, changeOperations[operation])
		if err != nil {
			t.Fatal(err)
		}
		if operation == "his-manual" {
			if len(goods) != 2 || skipped != 0 {
				t.Fatalf("HIS 操作不应过滤相同值: %+v, %d", goods, skipped)
			}
		} else if len(goods) != 1 || goods[0].SPDID != "2" || skipped != 1 {
			t.Fatalf("二值操作过滤失败: %+v, %d", goods, skipped)
		}
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMaterialChangeEnableAlwaysSavesAndReturnsBill(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/validate":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case changePath + "checkBeforeAdd", changePath + "add":
			var request struct {
				Status  int              `json:"status"`
				Type    int              `json:"maintainStatus"`
				Details []map[string]any `json:"subList"`
			}
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Status != 10 || request.Type != 10 || len(request.Details) != 1 {
				t.Errorf("意外的原站请求: %+v %v", request, err)
			}
			if len(request.Details) == 1 && request.Details[0]["newValue"] != float64(10) {
				t.Errorf("意外的启用值: %+v", request.Details)
			}
			if r.URL.Path == changePath+"add" {
				fmt.Fprint(w, `{"code":0,"data":null}`)
			} else {
				fmt.Fprint(w, `{"code":0,"data":null}`)
			}
		default:
			t.Errorf("意外的原站接口: %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery(`SELECT h.id,CAST`).WithArgs(deptimport.CorpID, "1", "p").WillReturnRows(sqlmock.NewRows([]string{"id", "spd_id", "prov_id", "name", "gg", "old", "pur_mode", "unit", "supplier", "manufacturer", "price", "certificate", "mi_gg", "mi_type", "field_code3"}).AddRow("h00a2|hosGood-1", "1", "p", "材料", "规格", "0", "10", "个", "供应商", "厂家", 10, "证号", nil, nil, nil))
	mock.ExpectQuery(`SELECT m.ID FROM hos_goods_chg_main`).WithArgs(10, "h00a2|hosGood-1", "测试", "user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}))
	mock.ExpectQuery(`SELECT m.ID FROM hos_goods_chg_main`).WithArgs(10, "h00a2|hosGood-1", "测试", "user-1").WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("B123"))
	mock.ExpectQuery(`SELECT HOS_GOODS_ID`).WithArgs("B123").WillReturnRows(sqlmock.NewRows([]string{"goods_id", "new_value", "remark"}).AddRow("h00a2|hosGood-1", "10", "测试"))
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.TimeoutSeconds = 5
	cfg.SPD.ValidatePath = "/validate"
	cfg.SPD.ValidateMethod = "GET"
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "admin", DisplayName: "管理员", Tag: "token", LoginResult: json.RawMessage(`{"data":{"userId":"user-1"}}`), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	s := Server{SPD: &spd.Client{Config: cfg}, Store: store, Materials: &materials.Service{DB: db}}
	request := httptest.NewRequest("POST", "/api/materials/change/submit", strings.NewReader(`{"operation":"enable","selections":[{"spd_id":"1","supplier_id":"p"}],"remark":"测试","submit":true}`))
	request.AddCookie(&http.Cookie{Name: cookieName, Value: id})
	response := httptest.NewRecorder()
	s.submitMaterialChange(response, request)
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"bill_id":"B123"`) {
		t.Fatalf("错误的结果: %d %s", response.Code, response.Body.String())
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestMaterialChangePayloadValues(t *testing.T) {
	for _, tc := range []struct {
		operation, old, new string
		wantOld, wantNew    any
	}{
		{"enable", "0", "1", 11, 10}, {"disable", "1", "0", 10, 11},
		{"purchase-on", "0", "1", 31, 30}, {"purchase-off", "1", "0", 30, 31},
		{"charge-on", "0", "1", 41, 40}, {"charge-off", "1", "0", 40, 41},
		{"temporary-on", "0", "1", 21, 20}, {"temporary-off", "1", "0", 20, 21},
		{"stock-off", "0", "1", "0", "1"}, {"stock-on", "1", "0", "1", "0"},
		{"his-manual", "L1", "L2", "L1", "L2"}, {"tender", "2026-01-01 00:00:00", "2026-12-26", "2026-01-01 00:00:00", "2026-12-26 00:00:00"},
	} {
		t.Run(tc.operation, func(t *testing.T) {
			goods := []changeGood{{changeSelection: changeSelection{NewValue: tc.new}, ID: "h00a2|hosGood-1", OldValue: tc.old}}
			details, err := changeDetails(goods, changeOperations[tc.operation], "测试备注")
			if err != nil {
				t.Fatal(err)
			}
			d := details[0]
			if d["oldValue"] != tc.wantOld || d["newValue"] != tc.wantNew || d["remark"] != "测试备注" {
				t.Fatalf("错误的明细: %+v", d)
			}
		})
	}
}
