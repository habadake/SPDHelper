package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

func TestCatalogEditorSavesOriginalGoodsAndCompleteLinks(t *testing.T) {
	writes := make(chan catalogRecord, 3)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/lmmService/lmmGoodsInfo/queryAllByLimit":
			var req struct {
				QueryObject struct{ GoodsName, Kind string }
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.QueryObject.GoodsName != "0001" || req.QueryObject.Kind != "SPD" {
				t.Error("missing search")
			}
			fmt.Fprint(w, `{"code":0,"data":{"total":2,"data":[{"id":"00011","hosId":"h"},{"id":"0001","hosId":"h","version":23,"flag":"0","shelfCode":"S","goodsName":"纸","goodsGg":"A4","unit":"包","brand":"甲","remark":null}]}}`)
		case "/lmmService/lmmProvGoods/queryAll":
			fmt.Fprint(w, `{"code":"0","data":[{"id":"L1","goodsId":"0001","hosId":"h","provId":"A","provName":"甲公司","price":5.1000,"version":1,"isDefault":"1"},{"id":"L2","goodsId":"0001","hosId":"h","provId":"B","provName":"乙公司","price":10.2500,"version":2,"isDefault":"0"}]}`)
		case "/lmmService/lmmGoodsInfo/queryGoodKindById/0001":
			if r.Method != "GET" {
				t.Error("expected GET")
			}
			fmt.Fprint(w, `{"code":0,"data":["root","old"]}`)
		case "/lmmService/lmmGoodsInfo/update":
			if r.Method != "POST" {
				t.Error("expected POST")
			}
			var payload catalogRecord
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			writes <- payload
			fmt.Fprint(w, `{"code":0}`)
		default:
			t.Errorf("unexpected SPD route %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.TimeoutSeconds = 5
	s := Server{SPD: &spd.Client{Config: cfg}}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &materials.Service{DB: db, QueryTimeout: time.Second}
	request := func(method string, edit catalogEdit, status int) *httptest.ResponseRecorder {
		t.Helper()
		buf, _ := json.Marshal(edit)
		r := httptest.NewRequest(method, "/api/logistics/catalog/0001", bytes.NewReader(buf))
		w := httptest.NewRecorder()
		s.editCatalog(w, r, &spd.Session{Tag: "session"}, service, "h", "0001")
		if w.Code != status {
			t.Fatalf("status %d: %s", w.Code, w.Body.String())
		}
		return w
	}
	var edit catalogEdit
	w := request("GET", edit, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &edit); err != nil {
		t.Fatal(err)
	}
	if edit.Revision == "" || edit.Kind != "old" || edit.Brand != "甲" || len(edit.Quotes) != 2 || !edit.Quotes[0].Default || edit.Quotes[1].Price != "10.2500" {
		t.Fatal(edit)
	}
	stale := edit
	stale.Revision = "stale"
	request("POST", stale, 409)
	if len(writes) > 0 {
		t.Fatal("wrote stale data")
	}
	edit.Kind = "new"
	edit.Name = "打印纸"
	edit.Spec = "A5"
	edit.Remark = "测试"
	edit.Quotes = []catalogQuote{{SupplierID: "B", Price: "11.1234", Default: true}, {SupplierID: "C", Name: "错误名称", Price: "0"}}
	mock.ExpectQuery("FROM lmm_kind_code").WithArgs("h").WillReturnRows(sqlmock.NewRows([]string{"id", "p_id", "name"}).AddRow("root", "", "分类").AddRow("new", "root", "纸张"))
	mock.ExpectBegin()
	mock.ExpectQuery("FROM lmm_bas_company_info").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("C", "丙公司"))
	mock.ExpectCommit()
	request("POST", edit, 200)
	if len(writes) != 1 {
		t.Fatal("expected one update")
	}
	got := <-writes
	if got["id"] != "0001" || got["version"] != 23.0 || got["shelfCode"] != "S" || got["flag"] != "0" || got["goodsKind"] != "new" ||
		!reflect.DeepEqual(got["goodsKinds"], []any{"root", "new"}) || got["goodsName"] != "打印纸" || got["goodsGg"] != "A5" || got["remark"] != "测试" {
		t.Fatal(got)
	}
	expected := []any{
		map[string]any{"id": "L2", "goodsId": "0001", "hosId": "h", "provId": "B", "provName": "乙公司", "price": 11.1234, "version": 2.0, "isDefault": 1.0},
		map[string]any{"id": "", "provId": "C", "provName": "丙公司", "price": 0.0, "isDefault": 0.0},
	}
	if !reflect.DeepEqual(got["lmmProvGoods"], expected) {
		t.Fatal(got["lmmProvGoods"])
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestCatalogEditValidation(t *testing.T) {
	edit := catalogEdit{Revision: "revision", Name: "物资", Unit: "件", Spec: "大", Kind: "K", Quotes: []catalogQuote{}}
	if err := edit.validate(); err != nil {
		t.Fatal(err)
	}
	good := catalogQuote{SupplierID: "A", Default: true, Price: "1000000000.0000"}
	edit.Quotes = []catalogQuote{good}
	if err := edit.validate(); err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][]catalogQuote{nil, {good, good}, {good, {SupplierID: "B", Default: true, Price: "2"}}, {{SupplierID: "B", Price: "-1"}}, {{SupplierID: "B", Price: "10.00001"}}, {{SupplierID: "B", Price: "1000000000.01"}}} {
		edit.Quotes = invalid
		if edit.validate() == nil {
			t.Fatalf("accepted invalid quotes %+v", invalid)
		}
	}
	kinds := []logisticsKind{{ID: "root"}, {ID: "leaf", Parent: "root"}}
	for _, id := range []string{"root", "unknown"} {
		if _, err := catalogKindPath(id, kinds); err == nil {
			t.Fatalf("accepted kind %q", id)
		}
	}
}

func TestCatalogInsert(t *testing.T) {
	var payload catalogRecord
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/lmmService/lmmGoodsInfo/insert" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		fmt.Fprint(w, `{"code":"0"}`)
	}))
	defer upstream.Close()
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.TimeoutSeconds = 5
	s := Server{SPD: &spd.Client{Config: cfg}}
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	service := &materials.Service{DB: db, QueryTimeout: time.Second}
	input := catalogEdit{Kind: "K", Name: "纸", Spec: "A4", Manufacturer: "纸厂", Unit: "包"}
	send := func(status int) {
		t.Helper()
		raw, _ := json.Marshal(input)
		r := httptest.NewRequest("POST", catalogInsertPath, bytes.NewReader(raw))
		w := httptest.NewRecorder()
		s.editCatalog(w, r, &spd.Session{Tag: "session"}, service, "h", "")
		if w.Code != status {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	send(400)
	input.Quotes = []catalogQuote{{SupplierID: "a", Price: "0"}, {SupplierID: "b", Price: "3.1425", Default: true}}
	mock.ExpectQuery("FROM lmm_kind_code").WithArgs("h").WillReturnRows(sqlmock.NewRows([]string{"id", "p_id", "name"}).AddRow("P", "", "办公").AddRow("K", "P", "纸张"))
	mock.ExpectBegin()
	mock.ExpectQuery("FROM lmm_bas_company_info").WillReturnRows(sqlmock.NewRows([]string{"id", "name"}).AddRow("a", "甲").AddRow("b", "乙"))
	mock.ExpectCommit()
	send(200)
	if payload["mfrsName"] != "纸厂" || payload["goodsKind"] != "K" || !reflect.DeepEqual(payload["goodsKinds"], []any{"P", "K"}) || payload["brand"] != nil {
		t.Fatal(payload)
	}
	links := payload["lmmProvGoods"].([]any)
	if len(links) != 2 || !reflect.DeepEqual(links[1], map[string]any{"id": "", "provId": "b", "provName": "乙", "isDefault": 1.0, "price": 3.1425}) {
		t.Fatal(links)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
