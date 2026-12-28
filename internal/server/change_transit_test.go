package server

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"
	"nimaime/spdhelper/internal/spd"
)

func TestTransitCloseRechecksSelectionAndRoutesOrders(t *testing.T) {
	const rows = `[
		{"billId":"A","explain":"请购在途","hosGoodsId":"H-001"},
		{"billId":"A","explain":"请购在途","hosGoodsId":"H-001"},
		{"billId":"P","explain":"采购在途","hosGoodsId":"H-001"},
		{"billId":"L","explain":"采购在途","hosGoodsId":"H-002"},
		{"billId":"L","explain":"采购在途","hosGoodsId":"H-003"},
		{"billId":"V","explain":"采购在途","hosGoodsId":"H-004"},
		{"billId":"","explain":"库存在途","hosGoodsId":"H-005"}
	]`
	var writes []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/validate":
			io.WriteString(w, `{"code":0,"data":[]}`)
		case changePath + "getById/C":
			io.WriteString(w, `{"id":"C","hosId":"hospital","maintainStatus":31,"subList":[{"hosGoodsId":"H-001"}]}`)
		case changePath + "decideGoodsOnWays4StopPurchase":
			io.WriteString(w, `{"code":0,"data":`+rows+`}`)
		case applySubPath + "listVo/":
			var q purchaseCloseRow
			if json.NewDecoder(r.Body).Decode(&q) != nil || q.text("billId") != "A" {
				t.Error("wrong requisition")
			}
			state := "10"
			if len(writes) > 0 {
				state = "99"
			}
			io.WriteString(w, `{"code":0,"data":[
			{"id":"A1","billId":"A","goodsId":"H-001","ableClose":1,"subState":`+state+`,"version":1234567890123456789},
			{"id":"A2","billId":"A","goodsId":"H-002","ableClose":1,"subState":10},
			{"id":"A3","billId":"A","goodsId":"H-001","ableClose":0,"subState":10}]}`)
		case "/unitPackageService/applyMgr/deptBuyMain/colseBill":
			var line purchaseCloseRow
			if json.NewDecoder(r.Body).Decode(&line) != nil || line.text("version") != "1234567890123456789" || line.text("closeReason") != "产品变更单 C 关闭在途" || line.text("operationName") != "明细关闭" || line.text("goodsId") != "H-001" || string(line["subState"]) != "10" || line.text("billId") != "A" {
				t.Error("wrong requisition payload")
			}
			writes = append(writes, line.text("id"))
			io.WriteString(w, `{"code":99}`)
		case purchaseServicePath + "getPurchase/P":
			io.WriteString(w, `{"code":0,"data":{"id":"PID","billId":"P","status":50,"purchaseList":[
			{"id":"P1","billId":"PID","hosGoodsId":"H-001","status":10,"hosPurQty":5,"receiveHosQty":2},
			{"id":"P2","billId":"PID","hosGoodsId":"H-002","status":10,"hosPurQty":5,"receiveHosQty":0},
			{"id":"P3","billId":"PID","hosGoodsId":"H-001","status":10,"hosPurQty":5,"receiveHosQty":5}]}}`)
		case purchaseServicePath + "closePurchaseList":
			var line purchaseCloseRow
			if json.NewDecoder(r.Body).Decode(&line) != nil || line.text("mainStatus") != "50" {
				t.Error("wrong purchase payload")
			}
			writes = append(writes, line.text("id"))
			io.WriteString(w, `{"code":"0"}`)
		default:
			t.Errorf("unexpected %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, item := range []struct {
		bill, mode string
		expired    bool
	}{{"P", "20", true}, {"L", "10", true}, {"V", "10", false}} {
		mock.ExpectQuery("p.ext_datetime2 IS NULL OR p.ext_datetime2 < CURRENT_DATE.*p.purchase_company_id = .*p.bill_id=").
			WithArgs("hospital", "user", "user", item.bill).
			WillReturnRows(sqlmock.NewRows([]string{"id", "mode", "status", "expired", "unique"}).AddRow(item.bill+"ID", item.mode, 30, item.expired, true))
	}
	s, id := purchaseCloseTestServer(t, db, upstream.URL)
	if err := s.Store.UpdateSupplier(id, func(login *spd.SupplierSession) {
		login.Tag = "supplier"
		login.Profile = json.RawMessage(`{"corpId":"hospital"}`)
	}); err != nil {
		t.Fatal(err)
	}
	s.supplier.client.Transport = supplierTransport(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch r.URL.Path {
		case purchaseCloseListPath:
			io.WriteString(w, `{"code":0,"data":{"total":1,"data":[{"billId":"L","id":"LID","status":30}]}}`)
		case purchaseClosePath:
			var batch []purchaseCloseRow
			if json.NewDecoder(r.Body).Decode(&batch) != nil || len(batch) != 1 {
				t.Fatal("invalid batch")
			}
			writes = append(writes, batch[0].text("id"))
			io.WriteString(w, `{"code":0}`)
		default:
			t.Fatalf("unexpected %s", r.URL.Path)
		}
		response := w.Result()
		response.Request = r
		return response, nil
	})
	body := `{"rows":` + strings.TrimSuffix(rows, "]") + `,{"billId":"forged","explain":"采购在途","hosGoodsId":"H-001"}]}`
	r := httptest.NewRequest("POST", "/api/change-bills/C/transit-close", strings.NewReader(body))
	r.AddCookie(&http.Cookie{Name: cookieName, Value: id})
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var results []transitResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &results) != nil || len(results) != 6 {
		t.Fatal(w.Code, w.Body.String())
	}
	if got := strings.Join(writes, ","); got != "A1,P1,LID" {
		t.Fatal(got)
	}
	counts := map[string]int{}
	for _, result := range results {
		counts[result.Status]++
	}
	if counts["成功"] != 3 || counts["跳过"] != 3 {
		t.Fatal(results)
	}
	if err := mock.ExpectationsWereMet(); err != nil {
		t.Fatal(err)
	}
}

func TestTransitApplyRequiresConfirmedClosure(t *testing.T) {
	const pending = `{"id":"L1","billId":"A","goodsId":"G","subState":10,"subStateStr":"待处理","ableClose":1}`
	const closed = `{"id":"L1","billId":"A","goodsId":"G","subState":"99"}`
	for _, tt := range []struct {
		name, response, after, status, message string
	}{
		{"confirmed", `{"code":"0"}`, closed, "成功", "请购明细已关闭"},
		{"unchanged", `{"code":0}`, pending, "失败", "待处理"},
		{"other line closed", `{"code":99}`, pending + "," + strings.Replace(closed, "L1", "L2", 1), "失败", "待处理"},
		{"wrong goods", `{"code":0}`, strings.Replace(closed, `"G"`, `"X"`, 1), "失败", "无法回查"},
		{"missing", `{"code":0}`, "", "失败", "无法回查"},
		{"duplicate", `{"code":0}`, closed + "," + closed, "失败", "无法唯一核对"},
		{"read failed", `{"code":0}`, "invalid", "失败", "无法读取"},
		{"rejected", `{"code":98,"msg":"拒绝操作"}`, closed, "失败", "拒绝操作"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writes := 0
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case applySubPath + "listVo/":
					data := pending
					if writes > 0 {
						data = tt.after
					}
					io.WriteString(w, `{"code":0,"data":[`+data+`]}`)
				case applyClosePath:
					writes++
					io.WriteString(w, tt.response)
				default:
					t.Errorf("unexpected %s", r.URL.Path)
					w.WriteHeader(404)
				}
			}))
			defer upstream.Close()
			s, id := purchaseCloseTestServer(t, nil, upstream.URL)
			login, err := s.Store.Get(id)
			if err != nil {
				t.Fatal(err)
			}
			order := transitOrder{kind: transitApply, bill: "A", goods: map[string]bool{"G": true}}
			got := s.closeTransitApply(t.Context(), login, "hospital", order, "关闭在途")
			if writes != 1 || len(got) != 1 || got[0].Status != tt.status || !strings.Contains(got[0].Message, tt.message) {
				t.Fatalf("writes=%d results=%+v", writes, got)
			}
		})
	}
}
