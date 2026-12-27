package server

import (
	"fmt"
	"io"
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

func TestCatalogRows(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mock.ExpectQuery("FROM lmm_kind_code").WithArgs("hos").WillReturnRows(sqlmock.NewRows([]string{"id", "p_id", "name"}).
		AddRow("k1", "", "后勤").AddRow("k2", "k1", "文具"))
	mock.ExpectQuery("FROM lmm_goods_info g .* FROM lmm_prov_goods .* ON p.goods_id = g.id").
		WithArgs("hos", "hos", "hos").WillReturnRows(sqlmock.NewRows(strings.Fields("id name spec unit date flag link prov supplier is_default price kinds")).
		AddRow("001", "铅笔", "HB", "支", "2026-01-02 03:04:05", "1", "a", "p1", "甲", "1", "1.2300", "k2").
		AddRow("001", "铅笔", "HB", "支", "2026-01-02 03:04:05", "1", "b", "p2", "乙", "0", "1.3000", "k2").
		AddRow("002", "纸", "A4", "包", "", "0", "", "", "", "", nil, ""))
	data, err := readCatalog(t.Context(), db, "hos")
	if err != nil || len(data.Kinds) != 2 || data.Kinds[1].Parent != "k1" || len(data.Rows) != 3 {
		t.Fatal(data, err)
	}
	a, b, c := data.Rows[0], data.Rows[1], data.Rows[2]
	if a.ID != b.ID || a.LinkID != "a" || a.IsDefault != "1" || b.LinkID != "b" || b.Price != "1.3000" || b.IsDefault != "0" ||
		c.LinkID != "" || c.Price != "" || c.Flag != "0" || len(c.Kinds) != 0 {
		t.Fatal(data.Rows)
	}
}

func TestCatalogActions(t *testing.T) {
	calls := make(chan string, 8)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/validate" {
			fmt.Fprint(w, `{"code":0,"data":[]}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		calls <- r.Method + " " + r.URL.Path + " " + string(body)
		if r.URL.Path == "/lmmService/lmmProvGoods/deleteById/rejected" {
			fmt.Fprint(w, `{"code":1,"msg":"不可解除"}`)
			return
		}
		fmt.Fprint(w, `{"code":"0"}`)
	}))
	defer upstream.Close()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var cfg config.Config
	cfg.SPD.BaseURL = upstream.URL
	cfg.SPD.TimeoutSeconds = 5
	cfg.SPD.ValidatePath = "/validate"
	cfg.SPD.ValidateMethod = "GET"
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour), LoginResult: []byte(`{"data":{"corpId":"hos"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	s := Server{SPD: &spd.Client{Config: cfg}, Store: store, Materials: &materials.Service{DB: db, QueryTimeout: time.Second}}
	check := func(body string, status int, expected string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/api/logistics/catalog", strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		response := httptest.NewRecorder()
		s.logisticsCatalog(response, req)
		if response.Code != status {
			t.Fatalf("status %d: %s", response.Code, response.Body.String())
		}
		var actual string
		select {
		case actual = <-calls:
		default:
		}
		if actual != expected || len(calls) > 0 {
			t.Fatalf("got %q, expected %q", actual, expected)
		}
	}
	for flag, action := range []string{"disable", "enable"} {
		mock.ExpectQuery("SELECT id FROM lmm_goods_info WHERE hos_id=.* AND id=.* AND flag=").WithArgs("hos", "001", fmt.Sprint(1-flag)).
			WillReturnRows(sqlmock.NewRows([]string{"id"}).AddRow("001"))
		check(fmt.Sprintf(`{"id":"001","action":"%s"}`, action), 200,
			fmt.Sprintf(`POST /lmmService/lmmGoodsInfo/updateGoodsInfoFlag {"flag":%d,"ids":["001"]}`, flag))
	}
	check(`{"action":"remove","id":"001"}`, 400, "")
	check(`{"action":"edit","id":"001"}`, 400, "")
	for _, link := range []string{"link1", "stale", "rejected"} {
		records := sqlmock.NewRows([]string{"id"})
		if link != "stale" {
			records.AddRow(link)
		}
		mock.ExpectQuery("SELECT id FROM lmm_prov_goods WHERE hos_id=.* AND id=.* AND goods_id=.* AND prov_id=").
			WithArgs("hos", link, "001", "p1").WillReturnRows(records)
		body := fmt.Sprintf(`{"id":"001","action":"remove","link_id":"%s","supplier_id":"p1"}`, link)
		if link == "stale" {
			check(body, 409, "")
			continue
		}
		status := 200
		if link == "rejected" {
			status = 502
		}
		check(body, status, "POST /lmmService/lmmProvGoods/deleteById/"+link+" ")
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
