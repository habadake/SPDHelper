package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestDetailConditions(t *testing.T) {
	f := detailFilter{summaryFilter: summaryFilter{Start: "2026-11-11", End: "2026-12-10", Departments: []string{"a", "b"}, Goods: "针", Mode: "20", Supplier: "s", Manufacturer: "厂", Charging: "0", Volume: "1"}, Stock: []string{"x", "y"}, Bill: "x'01"}
	q, args, err := f.query()
	if err != nil || len(args)+2 != strings.Count(q, "?") || args[1] != "2026-12-11" || args[len(args)-1] != "%x'01%" || strings.Contains(q, f.Bill) {
		t.Fatal(err, args, q)
	}
	for _, fragment := range []string{"t.out_date >= ? AND t.out_date < ?", "COALESCE(sui.operation_room, su.operation_room, t.out_dept_id) IN (?,?)", "t.out_dept_id IN (?,?)", "t.hos_goods_name LIKE ? OR t.goods_gg LIKE ?", "t.pur_mode IN (20,25)", "g.hos_mfrs_name LIKE ?", "t.prov_id = ?", "t.normal_contract_id IS NOT NULL", "IF(g.charging = 1, 1, 0) = ?", detailBill + " LIKE ?", "LIMIT ? OFFSET ?"} {
		if !strings.Contains(q, fragment) {
			t.Error(fragment)
		}
	}
	f.Mode = "10"
	if _, _, err = f.query(); err == nil {
		t.Fatal("low value accepted")
	}
}

func detailTestServer(t *testing.T, svc *materials.Service) (*Server, string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"code":200,"data":[]}`) }))
	t.Cleanup(upstream.Close)
	var c config.Config
	c.SPD.BaseURL = upstream.URL
	c.SPD.TimeoutSeconds = 5
	c.SPD.ValidatePath = "/validate"
	c.SPD.ValidateMethod = "GET"
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "test", Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return &Server{SPD: &spd.Client{Config: c}, Store: store, Materials: svc, exportSlots: make(chan struct{}, 1)}, id
}

func TestDetailPagesAndExport(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, id := detailTestServer(t, &materials.Service{DB: db, QueryTimeout: 5 * time.Second, ExportTimeout: 5 * time.Second})
	post := func(fn http.HandlerFunc, body string, status int) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest("POST", "/", strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		fn(w, req)
		if w.Code != status {
			t.Fatalf("got %d, expected %d", w.Code, status)
		}
		return w
	}
	for _, path := range []string{"/api/reports/consumption-detail", "/api/reports/consumption-detail/export"} {
		w := httptest.NewRecorder()
		New(config.Config{}, nil).ServeHTTP(w, httptest.NewRequest("POST", path, nil))
		if w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	post(s.consumptionDetail, `{"page":1,"page_size":501}`, 400)
	post(s.exportConsumptionDetail, `{"query_id":"stale"}`, 409)
	keys := func() *sqlmock.Rows { return sqlmock.NewRows([]string{"id", "date", "dept", "goods", "use"}) }
	first := keys()
	for i := 0; i < 500; i++ {
		first.AddRow(fmt.Sprint(i), "2026-12-23 10:00:00", "B", 10, "")
	}
	stmt := mock.ExpectPrepare("SELECT t.id, t.out_date.*LIMIT .* OFFSET")
	stmt.ExpectQuery().WithArgs("2026-12-23", "2026-12-24", 500, 0).WillReturnRows(first)
	stmt.ExpectQuery().WithArgs("2026-12-23 10:00:00", "2026-12-24", 500, 500).WillReturnRows(keys().AddRow("500", "2026-12-23 10:00:00", "B", 2, "u").AddRow("501", "2026-12-23 10:01:00", "A", 20, "v"))
	page := func(n int) *sqlmock.Rows {
		rows := sqlmock.NewRows([]string{"price", "qty", "amount", "icd_code", "platform_code", "his_code", "record_no", "patient_name", "dept", "stock_dept", "goods_id"})
		for i := 0; i < n; i++ {
			rows.AddRow("12.50", "-2", "-25.00", "001234567890123456789012345", "000123", "000456", "0007", "测试", "一科", "二科", "0012")
		}
		return rows
	}
	selectPage := regexp.QuoteMeta("SELECT SUBSTRING_INDEX(t.hos_goods_id, '-', -1) AS goods_id") + ".*g.icd_code AS icd_code, g.hit_code AS platform_code, g.erp_code AS his_code.*su.patient_id AS record_no, p.cname AS patient_name.*ORDER BY page.seq LIMIT"
	mock.ExpectQuery(selectPage).WithArgs("501", "v", "A", "500", "u", "B", 2).WillReturnRows(page(2))
	w := post(s.consumptionDetail, `{"filters":{"start_date":"2026-12-23","end_date":"2026-12-23"},"page":1,"page_size":2}`, 200)
	var data struct {
		Token string `json:"query_id"`
		Total int
		Rows  []detailRow
	}
	if err = json.Unmarshal(w.Body.Bytes(), &data); err != nil || len(data.Rows) != 2 || data.Total != 502 || data.Rows[0]["qty"] != -2.0 || data.Rows[0]["price"] != 12.5 || data.Rows[0]["amount"] != -25.0 || data.Rows[0]["record_no"] != "0007" {
		t.Fatal(data, err)
	}
	if data.Rows[0]["platform_code"] != "000123" || data.Rows[0]["his_code"] != "000456" {
		t.Fatal("unexpected product codes", data.Rows[0])
	}
	mock.ExpectQuery(selectPage).WillReturnRows(page(2))
	post(s.consumptionDetail, fmt.Sprintf(`{"query_id":%q,"page":2,"page_size":500}`, data.Token), 200)
	post(s.consumptionDetail, fmt.Sprintf(`{"query_id":%q,"page":3,"page_size":500}`, data.Token), 400)
	mock.ExpectQuery(selectPage).WillReturnRows(page(500))
	mock.ExpectQuery(selectPage).WillReturnRows(page(2))
	w = post(s.exportConsumptionDetail, fmt.Sprintf(`{"query_id":%q,"fields":["dept","record_no","patient_name","stock_dept","goods_id","price","qty","amount","icd_code","platform_code","his_code"]}`, data.Token), 200)
	_, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if err != nil || !regexp.MustCompile(`^SPD消耗明细表_\d{8}_\d{6}\.xlsx$`).MatchString(params["filename"]) {
		t.Fatal(err, params)
	}
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	sheet, err := archive.Open("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	defer sheet.Close()
	raw, err := io.ReadAll(sheet)
	if err != nil || bytes.Count(raw, []byte("<row ")) != 503 {
		t.Fatal(err)
	}
	for _, v := range []string{
		`xSplit="5" ySplit="1" topLeftCell="F2" activePane="bottomRight" state="frozen"`,
		`r="F503" s="0" t="inlineStr"><is><t xml:space="preserve">0012</t>`,
		`r="G503" s="2"><v>12.5`, `r="H503" s="2"><v>-2`, `r="I503" s="2"><v>-25`,
		`r="K503" s="0" t="inlineStr"><is><t xml:space="preserve">000123</t>`,
		`r="L503" s="0" t="inlineStr"><is><t xml:space="preserve">000456</t>`,
		">0007</t>", ">001234567890123456789012345</t>", ">502</t>",
	} {
		if !bytes.Contains(raw, []byte(v)) {
			t.Error(v)
		}
	}
	if err = mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}
