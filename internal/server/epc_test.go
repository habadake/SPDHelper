package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestEPCScanQueue(t *testing.T) {
	var traceCalls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/validate":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case "/spdHERPService/stockPile/epcTracability":
			traceCalls.Add(1)
			if r.Header.Get("X-US") != "alice" {
				t.Error("mobile lookup used another user's session")
			}
			fmt.Fprint(w, `{"code":0,"data":{"useStatus":"已消耗","goodsId":"h00a2|hosGood-3194801","goodsName":"示例耗材","goodsGg":"规格","stocName":"手术库房","kcDeptName":"库存科室","jfDeptName":"计费科室","patientId":"1234","patientName":"示例患者","price":12.50,"traceablityNodes":[{"inType":"采购","rowNum":1,"billId":"B1","fillDate":"2026-12-26 12:00:00","inDeptName":"库房"}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	var c config.Config
	c.Server.DataDir = t.TempDir()
	c.SPD.BaseURL = upstream.URL
	c.SPD.ValidatePath = "/validate"
	c.SPD.ValidateMethod = "GET"
	c.SPD.TimeoutSeconds = 5
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	login := func(username string) string {
		t.Helper()
		id, err := store.Create(&spd.Session{Username: username, Tag: username, ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	owner, other := login("alice"), login("bob")
	app := New(c, store)
	request := func(method, path, token, cookie, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: cookieName, Value: cookie})
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	pair := func(cookie, body string) string {
		t.Helper()
		w := request(http.MethodPost, "/api/epc/pair", "", cookie, body)
		var result struct{ Token string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Token) != 64 {
			t.Fatalf("unexpected pair response: %d %s", w.Code, w.Body)
		}
		return result.Token
	}
	token := pair(owner, "{}")
	if pair(owner, "{}") != token || pair(other, "{}") == token {
		t.Fatal("token not stable or not isolated by user")
	}
	payload := `{"epcs":["e123456789012345","E123456789012345","E1234567890123456","x"],"epc":" E123456789012346 "}`
	w := request(http.MethodPost, "/api/epc/scan", token, "", payload)
	var result struct {
		Accepted int
		EPCs     []string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Accepted != 2 {
		t.Fatalf("unexpected scan response: %d %s", w.Code, w.Body)
	}
	w = request(http.MethodPost, "/api/epc/scan", token, "", payload)
	if !strings.Contains(w.Body.String(), `"accepted":0`) {
		t.Fatalf("duplicate queue submission: %s", w.Body)
	}
	if traceCalls.Load() != 0 {
		t.Fatal("batch scan unexpectedly queried SPD")
	}
	for _, body := range []string{`{"epc":"e123456789012345"}`, `{"epcs":["E123456789012345","e123456789012345"]}`} {
		w = request(http.MethodPost, "/api/epc/scan", token, "", body)
		var response struct {
			Accepted int
			Trace    struct {
				Success           bool
				EPC               string
				MaterialID        string `json:"material_id"`
				Warehouse         string
				BillingDepartment string `json:"billing_department"`
				Price             string
				Nodes             []struct {
					Type   string
					BillID string `json:"bill_id"`
				}
			}
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil ||
			response.Accepted != 0 || !response.Trace.Success || response.Trace.EPC != "E123456789012345" ||
			response.Trace.MaterialID != "3194801" || response.Trace.Warehouse != "手术库房" ||
			response.Trace.BillingDepartment != "计费科室" || response.Trace.Price != "12.50" ||
			len(response.Trace.Nodes) != 1 || response.Trace.Nodes[0].Type != "采购" || response.Trace.Nodes[0].BillID != "B1" {
			t.Fatalf("unexpected single EPC detail: %d %s", w.Code, w.Body)
		}
	}
	if traceCalls.Load() != 2 {
		t.Fatal("single scans must return fresh trace results, even when already queued")
	}
	store.Delete(owner)
	app = New(c, store)
	if w = request(http.MethodPost, "/api/epc/scan", token, "", `{"epc":"E123456789012347"}`); w.Code != 200 {
		t.Fatalf("token did not survive logout and restart: %d %s", w.Code, w.Body)
	}
	if !strings.Contains(w.Body.String(), `"error_code":"spd_login_required"`) {
		t.Fatalf("wrong offline trace response: %s", w.Body)
	}
	owner = login("alice")
	if pair(owner, "{}") != token {
		t.Fatal("token changed on new session")
	}
	if w = request(http.MethodGet, "/api/epc/scan", "", other, ""); w.Code != 200 || strings.Contains(w.Body.String(), "E123456789012346") {
		t.Fatalf("cross-account queue access: %d %s", w.Code, w.Body)
	}
	if w = request(http.MethodGet, "/api/epc/scan", "", owner, ""); w.Code != 200 || !strings.Contains(w.Body.String(), "E123456789012346") || !strings.Contains(w.Body.String(), "E123456789012347") {
		t.Fatalf("persistent queue lost: %d %s", w.Code, w.Body)
	}
	if w = request(http.MethodGet, "/api/epc/scan", "", owner, ""); w.Code != 200 || strings.Contains(w.Body.String(), "E123456789012346") {
		t.Fatalf("queue not drained: %d %s", w.Code, w.Body)
	}
	newToken := pair(owner, `{"rotate":true}`)
	if newToken == token || pair(owner, "{}") != newToken {
		t.Fatal("token rotation failed")
	}
	if w = request(http.MethodPost, "/api/epc/scan", token, "", payload); w.Code != 401 {
		t.Fatalf("previous token accepted: %d", w.Code)
	}
	if w = request(http.MethodPost, "/api/epc/scan", newToken, "", payload); w.Code != 200 {
		t.Fatalf("new token rejected: %d", w.Code)
	}
}
func TestEPCTraceRawResult(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/validate":
			fmt.Fprint(w, `{"code":0,"data":[]}`)
		case "/spdHERPService/stockPile/epcTracability":
			if r.URL.Query().Get("epc") != "E123456789012345" || r.Header.Get("X-US") != "test" {
				t.Error("EPC or upstream authentication mismatch")
			}
			fmt.Fprint(w, `{"code":0,"data":{"useStatus":"已消耗","traceablityNodes":[{"inType":"采购"}]}}`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	var c config.Config
	c.SPD.BaseURL = upstream.URL
	c.SPD.ValidatePath = "/validate"
	c.SPD.ValidateMethod = "GET"
	c.SPD.TimeoutSeconds = 5
	store, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	owner, err := store.Create(&spd.Session{Tag: "test", ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	app := New(c, store)
	for _, tc := range []struct {
		code   string
		status int
	}{
		{"e123456789012345", 200},
		{"E1234567890123456", 400},
	} {
		r := httptest.NewRequest("GET", "/api/epc/trace?epc="+tc.code, nil)
		r.AddCookie(&http.Cookie{Name: cookieName, Value: owner})
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.status {
			t.Fatalf("status %d, body %s", w.Code, w.Body)
		}
		if tc.status == 200 && !strings.Contains(w.Body.String(), `"traceablityNodes":[{"inType":"采购"}]`) {
			t.Fatalf("missing raw nodes: %s", w.Body)
		}
	}
}
