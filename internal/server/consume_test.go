package server

import (
	"encoding/json"
	"fmt"
	"github.com/DATA-DOG/go-sqlmock"
	"net/http"
	"net/http/httptest"
	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/spd"
	"testing"
)

func TestConsumePreview(t *testing.T) {
	db, m, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	m.ExpectQuery("FROM sys_org").WithArgs("h00a2").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("j", "科室"))
	m.ExpectQuery("s.dept_id!='h00a2org-11899' AND s.qty>0 AND s.unique_code IN").WithArgs("h00a2", "A", "B", "C").WillReturnRows(sqlmock.NewRows([]string{"code", "id", "dept", "name", "goods", "title", "spec", "maker", "vendor", "price"}).AddRow("A", "1", "d", "库", "g", "耗材", "", "", "", "5").AddRow("B", "2", "d", "库", "g", "耗材", "", "", "", "5"))
	a := consumeRow{Code: "A", Patient: "甲", Record: "001", Billing: "科室"}
	b := a
	b.Code = "B"
	rows, err := lookupConsume(t.Context(), db, []consumeRow{a, b, b, {Code: "C", Patient: "乙"}})
	if err != nil {
		t.Fatal(err)
	}
	if rows[0].Problem != "" || rows[0].BillingID != "j" || rows[1].Problem == "" || rows[2].Problem == "" || rows[3].Patient != "" || rows[3].Dept != "（材料不在科室库）" {
		t.Fatal(rows)
	}
}

func TestConsumeGroupedSave(t *testing.T) {
	saves := 0
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case consumePath + "sickerBillingQuery":
			var q map[string]string
			json.NewDecoder(r.Body).Decode(&q)
			fmt.Fprintf(w, `{"code":0,"data":[{"id":"s%s","uniqueCode":"%s","hosGoodsId":"g","deptId":null,"batchNo":"batch"}]}`, q["uniqueCode"], q["uniqueCode"])
		case consumePath + "saveSickerBilling":
			saves++
			var bill struct {
				GoodsList                              []map[string]any
				PatientID, JfDeptID, OutDeptID, Filler string
			}
			if json.NewDecoder(r.Body).Decode(&bill) != nil || len(bill.GoodsList) != 2 || bill.PatientID != "001" || bill.JfDeptID != "j" || bill.OutDeptID != "d" || bill.Filler != "u" {
				t.Errorf("bad bill %+v", bill)
				return
			}
			for _, g := range bill.GoodsList {
				if g["goodsId"] != "g" || g["id"] != nil || g["stockTableId"] != "s"+fmt.Sprint(g["uniqueCode"]) || g["batchNo"] != "batch" {
					t.Error(g)
				}
			}
			fmt.Fprint(w, `{"code":"0","data":"OUT1"}`)
		default:
			t.Error(r.URL.Path)
		}
	}))
	defer upstream.Close()
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.TimeoutSeconds = 5
	s := Server{SPD: &spd.Client{Config: cfg}}
	login := &spd.Session{LoginResult: json.RawMessage(`{"data":{"userId":"u","corpId":"h00a2","corpName":"医院"}}`)}
	a := consumeRow{Code: "A", StockID: "sA", GoodsID: "g", Record: "001", BillingID: "j", DeptID: "d"}
	b := a
	b.Code = "B"
	b.StockID = "sB"
	bill, e := s.saveConsumption(t.Context(), login, []consumeRow{a, b})
	if e != nil || bill != "OUT1" || saves != 1 {
		t.Fatal(bill, e, saves)
	}
	b.StockID = "stale"
	if _, e = s.saveConsumption(t.Context(), login, []consumeRow{a, b}); e == nil || saves != 1 {
		t.Fatal("stale stock submitted")
	}
}
