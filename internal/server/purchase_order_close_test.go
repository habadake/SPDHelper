package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"

	"github.com/DATA-DOG/go-sqlmock"
)

func purchaseCloseTestServer(t *testing.T, db *sql.DB, baseURL string) (*Server, string) {
	t.Helper()
	var cfg config.Config
	cfg.Server.DataDir = t.TempDir()
	cfg.SPD.BaseURL = baseURL
	cfg.SPD.ValidatePath = "/validate"
	cfg.SPD.ValidateMethod = http.MethodGet
	cfg.SPD.TimeoutSeconds = 5
	store, err := session.New(cfg.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Tag: "intranet", ExpiresAt: time.Now().Add(time.Hour), LoginResult: json.RawMessage(`{"data":{"corpId":"hospital","userId":"user"}}`)})
	if err != nil {
		t.Fatal(err)
	}
	s := newHandler(cfg, store, nil, "", nil, &materials.Service{DB: db, QueryTimeout: time.Second})
	return s, id
}

func TestClosePurchaseOrder(t *testing.T) {
	validation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"data":[]}`)
	}))
	defer validation.Close()
	const exactRow = `{"id":"internal-id","billId":"PO123","status":"30","version":1234567890123456789}`
	const nullIDRow = `{"id":null,"billId":"PO123","status":30,"version":1234567890123456789}`
	const closedRow = `{"id":null,"billId":"PO123","status":"70"}`
	const differentIDRow = `{"id":"other-id","billId":"PO123","status":"30"}`
	for _, tc := range []struct {
		name        string
		local       string
		uniqueLocal bool
		supplier    string
		upstream    string
		result      string
		wantStatus  int
		wantCalls   int
	}{
		{"closed", "20", true, "hospital", exactRow, `{"code":"0"}`, 200, 2},
		{"closed with null supplier ID", "20", true, "hospital", nullIDRow, `{"code":0}`, 200, 2},
		{"rejected", "40", true, "hospital", exactRow, `{"code":1,"msg":"采购单已被处理"}`, 409, 2},
		{"unknown result", "40", true, "hospital", exactRow, `{}`, 502, 2},
		{"already closed locally", "70", true, "hospital", "", "", 409, 0},
		{"already closed externally", "50", true, "hospital", closedRow, "", 409, 1},
		{"only a partial match", "20", true, "hospital", "", "", 409, 1},
		{"supplier ID differs", "20", true, "hospital", differentIDRow, "", 409, 1},
		{"duplicate supplier bill number", "20", true, "hospital", nullIDRow + "," + differentIDRow, "", 409, 1},
		{"duplicate local bill number", "20", false, "hospital", "", "", 409, 0},
		{"no supplier login", "20", true, "", "", "", 428, 0},
		{"different organization", "20", true, "different", "", "", 403, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, sql, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			sql.ExpectQuery(`SELECT p.id, COALESCE\(p.status, ''\), NOT EXISTS .*FROM purchase p\s+WHERE p.purchase_company_id = .*p.bill_id = \?`).
				WithArgs("hospital", "user", "user", "PO123").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status", "unique", "mode"}).AddRow("internal-id", tc.local, tc.uniqueLocal, "10"))

			s, id := purchaseCloseTestServer(t, db, validation.URL)
			if tc.supplier != "" {
				err = s.Store.UpdateSupplier(id, func(login *spd.SupplierSession) {
					login.Tag = "supplier"
					login.Profile, _ = json.Marshal(map[string]string{"corpId": tc.supplier})
				})
				if err != nil {
					t.Fatal(err)
				}
			}
			var paths []string
			s.supplier.client.Transport = supplierTransport(func(r *http.Request) (*http.Response, error) {
				paths = append(paths, r.URL.Path)
				if r.Method != http.MethodPost || r.Header.Get("X-US") != "supplier" || r.Header.Get("X-APP-CODE") != spd.SupplierAppCode || r.Header.Get("X-JS-HASH") == "" {
					t.Fatal("request did not use the supplier session and POST protocol")
				}
				w := httptest.NewRecorder()
				switch r.URL.Path {
				case purchaseCloseListPath:
					var query struct {
						Object struct {
							BillID string `json:"billId"`
							CorpID string `json:"purchaseComId"`
						} `json:"queryObject"`
					}
					if json.NewDecoder(r.Body).Decode(&query) != nil || query.Object.BillID != "PO123" || query.Object.CorpID != "hospital" {
						t.Fatal("incorrect lookup scope")
					}
					rows := `{"id":null,"billId":"PO1234","status":"30"}`
					if tc.upstream != "" {
						rows += "," + tc.upstream
					}
					io.WriteString(w, `{"code":0,"msg":null,"data":{"total":2,"data":[`+rows+`]}}`)
				case purchaseClosePath:
					var batch []purchaseCloseRow
					if len(paths) != 2 || json.NewDecoder(r.Body).Decode(&batch) != nil || len(batch) != 1 ||
						batch[0].text("closingReason") != "测试关闭" {
						t.Fatal("close must submit one row with the supplied reason")
					}
					delete(batch[0], "closingReason")
					var original purchaseCloseRow
					if json.Unmarshal([]byte(tc.upstream), &original) != nil || !reflect.DeepEqual(batch[0], original) {
						t.Fatal("close altered the original supplier row")
					}
					io.WriteString(w, tc.result)
				default:
					t.Fatalf("unexpected upstream path %q", r.URL.Path)
				}
				response := w.Result()
				response.Request = r
				return response, nil
			})
			req := httptest.NewRequest(http.MethodPost, "/api/purchase-orders/PO123/close", strings.NewReader(`{"closingReason":"测试关闭"}`))
			req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || len(paths) != tc.wantCalls {
				t.Fatalf("got status %d and calls %v: %s", w.Code, paths, w.Body.String())
			}
			if w.Code == http.StatusOK && w.Body.String() != "{\"status\":\"70\"}\n" {
				t.Fatalf("wrong status response %s", w.Body.String())
			}
			if err := sql.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestClosePurchaseLine(t *testing.T) {
	const line = `{"id":"L2","billId":"PO123","status":10,"hosPurQty":"4.00","receiveHosQty":1.50,"hosGoodsId":"same","remark":"旧备注","version":1234567890123456789}`
	const other = `{"id":"L1","billId":"PO123","status":0,"hosGoodsId":"same"}`
	for _, tc := range []struct {
		name, mode, lines, result string
		wantStatus, wantCalls     int
	}{
		{"confirmed", "20", other + "," + line, `{"code":"0"}`, 200, 2},
		{"unconfirmed", "20", strings.Replace(line, ":10,", ":0,", 1), `{"code":0}`, 200, 2},
		{"not high value", "10", line, "", 409, 0},
		{"different line", "20", other, "", 409, 1},
		{"duplicate", "20", line + "," + line, "", 409, 1},
		{"different order", "20", strings.Replace(line, "PO123", "PO999", 1), "", 409, 1},
		{"partly shipped", "20", strings.Replace(line, ":10,", ":15,", 1), `{"code":0}`, 200, 2},
		{"fully shipped", "20", strings.Replace(line, ":10,", ":16,", 1), `{"code":0}`, 200, 2},
		{"partial receipt", "20", strings.Replace(line, ":10,", ":20,", 1), `{"code":0}`, 200, 2},
		{"received in full", "20", strings.Replace(line, "1.50", "4", 1), "", 409, 1},
		{"over received", "20", strings.Replace(line, "1.50", "5", 1), "", 409, 1},
		{"missing receipt", "20", strings.Replace(line, "1.50", "null", 1), "", 409, 1},
		{"already closed", "20", strings.Replace(line, ":10,", ":30,", 1), "", 409, 1},
		{"rejected", "20", line, `{"code":1,"msg":"明细已变更"}`, 409, 2},
		{"unknown result", "20", line, `{}`, 502, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("X-US") != "intranet" {
					t.Error("missing intranet session")
				}
				switch r.Method + " " + r.URL.Path {
				case "GET /validate":
					io.WriteString(w, `{"code":0,"data":[]}`)
				case "GET /spdHERPService/order/purchase/getPurchase/PO123":
					calls.Add(1)
					io.WriteString(w, `{"code":0,"data":{"id":"PO123","billId":"PO123","status":60,"purMode":20,"purchaseList":[`+tc.lines+`]}}`)
				case "POST /spdHERPService/order/purchase/closePurchaseList":
					calls.Add(1)
					var payload purchaseCloseRow
					if json.NewDecoder(r.Body).Decode(&payload) != nil || payload.text("id") != "L2" ||
						payload.text("remark") != "测试原因" || string(payload["mainStatus"]) != "60" ||
						string(payload["version"]) != "1234567890123456789" {
						t.Errorf("incorrect line payload: %v", payload)
					}
					io.WriteString(w, tc.result)
				default:
					t.Errorf("unexpected request %s", r.URL.Path)
				}
			}))
			defer upstream.Close()
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			mock.ExpectQuery("FROM purchase p WHERE p.purchase_company_id = .*p.bill_id = ").WithArgs("hospital", "user", "user", "PO123").
				WillReturnRows(sqlmock.NewRows([]string{"id", "status", "unique", "mode"}).AddRow("PO123", "60", true, tc.mode))
			s, id := purchaseCloseTestServer(t, db, upstream.URL)
			req := httptest.NewRequest(http.MethodPost, "/api/purchase-orders/PO123/lines/L2/close", strings.NewReader(`{"closingReason":"测试原因","id":"L1","version":0}`))
			req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
			w := httptest.NewRecorder()
			s.ServeHTTP(w, req)
			if w.Code != tc.wantStatus || int(calls.Load()) != tc.wantCalls {
				t.Fatalf("status %d, calls %d: %s", w.Code, calls.Load(), w.Body.String())
			}
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestPurchaseDetailReceipts(t *testing.T) {
	detail := purchaseOrderDetail{
		Header:       purchaseOrderHeader{PurMode: "20", Status: "50"},
		PurchaseList: []purchaseOrderLine{{ID: "first"}, {ID: "fourth"}, {ID: "missing"}},
	}
	var lines map[string]purchaseCloseRow
	if err := json.Unmarshal([]byte(`{
		"first":{"status":20,"hosPurQty":4.00,"receiveHosQty":4,"usedQty":0},
		"fourth":{"status":10,"hosPurQty":"2.00","receiveHosQty":"0.00","confirmHosQty":2}
	}`), &lines); err != nil {
		t.Fatal(err)
	}
	detail.applyReceipts(lines)
	first, fourth, missing := detail.PurchaseList[0], detail.PurchaseList[1], detail.PurchaseList[2]
	if first.CanClose || first.ReceivedQty != "4" || !fourth.CanClose || fourth.ReceivedQty != "0.00" ||
		missing.CanClose || detail.ReceiptWarning == "" {
		t.Fatalf("unexpected receipt state: %+v", detail)
	}
}
