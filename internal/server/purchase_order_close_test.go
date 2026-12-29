package server

import (
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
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

func TestBatchClosePurchaseOrders(t *testing.T) {
	validation := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"code":0,"data":[]}`)
	}))
	defer validation.Close()
	for _, tc := range []struct {
		name        string
		streaming   bool
		failBatch   int
		failStatus  int
		wantSizes   []int
		wantClosed  int
		wantPending int
	}{
		{name: "JSON response", wantSizes: []int{49, 50, 5}, wantClosed: 104},
		{name: "all batches succeed", streaming: true, wantSizes: []int{49, 50, 5}, wantClosed: 104},
		{name: "second batch fails", streaming: true, failBatch: 2, failStatus: 502, wantSizes: []int{49, 50}, wantClosed: 49, wantPending: 5},
		{name: "first batch needs supplier login", streaming: true, failBatch: 1, failStatus: 401, wantSizes: []int{49}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, mock, err := sqlmock.New()
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			s, sessionID := purchaseCloseTestServer(t, db, validation.URL)
			if err := s.Store.UpdateSupplier(sessionID, func(login *spd.SupplierSession) {
				login.Tag = "supplier"
				login.Profile = json.RawMessage(`{"corpId":"hospital"}`)
			}); err != nil {
				t.Fatal(err)
			}
			billIDs := make([]string, 105)
			for i := range billIDs {
				billIDs[i] = fmt.Sprintf("PO%03d", i)
			}
			var scopedBillIDs []string
			var expectedRows []purchaseCloseRow
			var reads []func()
			for group := range slices.Chunk(billIDs, 50) {
				args := []driver.Value{"hospital", "user", "user"}
				dbRows := sqlmock.NewRows([]string{"id", "json"})
				for _, billID := range group {
					args = append(args, billID)
					status := 50
					switch billID {
					case "PO000":
						status = 60
					case "PO001":
						status = 70
					case "PO002": // Omitted by the scoped database read.
						continue
					}
					source := fmt.Sprintf(`{
				"billRelationJson":null,"billType":null,"id":null,"billId":%q,
				"purchaseComId":null,"recOrgName":"测试医院","provName":"测试供应商",
				"status":%d,"sumAmount":107111.01,"version":null,"closingReason":"",
				"fillDate":"2025-09-01 16:03:04","lastUpdateDt":"2025-09-04 09:50:26",
				"purMode":60,"inSettlement":0,"purchaseList":null,"subPurMode":null,
				"branchId":"hospital-25","statusList":null
			}`, billID, status)
					dbRows.AddRow(billID, source)
					var row purchaseCloseRow
					if err := json.Unmarshal([]byte(source), &row); err != nil {
						t.Fatal(err)
					}
					row["closingReason"] = json.RawMessage(`"批量关闭原因"`)
					scopedBillIDs = append(scopedBillIDs, billID)
					expectedRows = append(expectedRows, row)
				}
				reads = append(reads, func() {
					mock.ExpectQuery(`SELECT p.id, JSON_OBJECT\( .*FROM purchase p .*WHERE p.purchase_company_id = .*NOT EXISTS .*p.bill_id IN \(`).
						WithArgs(args...).WillReturnRows(dbRows)
				})
			}
			reads[0]()
			var writes, submitted int
			w := httptest.NewRecorder()
			var progressBytes int
			s.supplier.client.Transport = supplierTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != http.MethodPost || r.URL.String() != "https://spdhw.cmic.com.cn/spdHDIService/order/purchase/getBatchclosePur" {
					t.Fatalf("unexpected upstream request: %s %s", r.Method, r.URL)
				}
				var rows []purchaseCloseRow
				if err := json.NewDecoder(r.Body).Decode(&rows); err != nil || writes >= len(tc.wantSizes) || len(rows) != tc.wantSizes[writes] {
					t.Fatalf("upstream request %d contained %d orders, decode error: %v", writes+1, len(rows), err)
				}
				if !reflect.DeepEqual(rows, expectedRows[submitted:submitted+len(rows)]) {
					t.Fatalf("upstream request %d changed order data or closing reason", writes+1)
				}
				if tc.streaming {
					var event purchaseBatchCloseEvent
					var lastClosed []string
					var skipped int
					if writes > 0 {
						lastClosed = scopedBillIDs[submitted-tc.wantSizes[writes-1] : submitted]
						skipped = 1
					}
					want := &purchaseBatchCloseProgress{
						Batch: writes + 1, TotalBatches: 3, BatchSize: min(50, len(billIDs)-writes*50),
						TotalOrders: len(billIDs), Skipped: skipped, ClosedBillIDs: lastClosed,
					}
					if !w.Flushed || json.Unmarshal(w.Body.Bytes()[progressBytes:], &event) != nil || !reflect.DeepEqual(event.Progress, want) {
						t.Fatalf("progress was not flushed before request %d: %s", writes+1, w.Body)
					}
					progressBytes = w.Body.Len()
					w.Flushed = false
				}
				submitted += len(rows)
				writes++
				upstream := httptest.NewRecorder()
				if writes == tc.failBatch {
					upstream.WriteHeader(tc.failStatus)
				} else {
					io.WriteString(upstream, `{"code":0}`)
					// The next group is read only after posting the current group.
					if writes < len(reads) {
						reads[writes]()
					}
				}
				response := upstream.Result()
				response.Request = r
				return response, nil
			})
			body, _ := json.Marshal(map[string]any{"billIds": billIDs, "closingReason": "批量关闭原因"})
			req := httptest.NewRequest(http.MethodPost, "/api/purchase-orders/batch-close", strings.NewReader(string(body)))
			req.AddCookie(&http.Cookie{Name: cookieName, Value: sessionID})
			if tc.streaming {
				req.Header.Set("Accept", purchaseCloseStreamType)
			}
			s.ServeHTTP(w, req)
			if err := mock.ExpectationsWereMet(); err != nil {
				t.Fatal(err)
			}
			if w.Code != http.StatusOK || writes != len(tc.wantSizes) {
				t.Fatalf("batch response: %d %s, %d writes", w.Code, w.Body, writes)
			}
			var result purchaseBatchCloseResult
			if tc.streaming {
				var event purchaseBatchCloseEvent
				if !w.Flushed || w.Result().Header.Get("Content-Type") != purchaseCloseStreamType ||
					json.Unmarshal(w.Body.Bytes()[progressBytes:], &event) != nil {
					t.Fatalf("missing terminal event: %s", w.Body)
				}
				if tc.failStatus == http.StatusUnauthorized {
					if event.Error == nil || event.Error.Status != http.StatusPreconditionRequired {
						t.Fatalf("missing supplier login error: %s", w.Body)
					}
					return
				}
				if event.Result == nil {
					t.Fatalf("missing batch result: %s", w.Body)
				}
				result = *event.Result
			} else if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(result.ClosedBillIDs, scopedBillIDs[:tc.wantClosed]) ||
				result.Skipped != 1 || result.Remaining != tc.wantPending || (result.Issue != "") != (tc.failBatch != 0) {
				t.Fatalf("batch result: %s", w.Body)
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
