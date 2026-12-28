package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

const (
	transitPurchase = "采购在途"
	transitApply    = "请购在途"
	applyClosePath  = "/unitPackageService/applyMgr/deptBuyMain/colseBill"
	applySubPath    = "/spdHERPService/applyMgr/deptBuySub/"
)

func (s *Server) changeTransit(ctx context.Context, login *spd.Session, bill purchaseCloseRow) (json.RawMessage, error) {
	var details []purchaseCloseRow
	if err := json.Unmarshal(bill["subList"], &details); err != nil {
		return nil, err
	}
	if len(details) == 0 {
		return json.RawMessage("[]"), nil
	}
	path := "decideGoodsOnWays"
	if bill.text("maintainStatus") == "31" {
		path = "decideGoodsOnWays4StopPurchase"
	}
	return changeCall(ctx, s.SPD, login, path, details)
}

type transitKey struct {
	Kind  string `json:"explain"`
	Bill  string `json:"billId"`
	Goods string `json:"hosGoodsId"`
}

type transitResult struct {
	Bill    string `json:"billId"`
	Goods   string `json:"hosGoodsId,omitempty"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

type transitOrder struct {
	kind, bill string
	goods      map[string]bool
}

func (o transitOrder) result(status, message string) []transitResult {
	return []transitResult{{Bill: o.bill, Status: status, Message: message}}
}

// Never use a browser-provided order or goods ID without a fresh SPD match.
func selectedTransit(selected []transitKey, current []purchaseCloseRow) ([]transitOrder, []transitResult) {
	available := make(map[transitKey]bool)
	for _, row := range current {
		available[transitKey{row.text("explain"), row.text("billId"), row.text("hosGoodsId")}] = true
	}
	var orders []transitOrder
	var results []transitResult
	index := make(map[[2]string]int)
	seen := make(map[transitKey]bool)
	for _, key := range selected {
		if seen[key] {
			continue
		}
		seen[key] = true
		if !available[key] || key.Bill == "" || key.Goods == "" || (key.Kind != transitApply && key.Kind != transitPurchase) {
			results = append(results, transitResult{key.Bill, key.Goods, "跳过", "不支持该类型或已不在途"})
			continue
		}
		group := [2]string{key.Kind, key.Bill}
		i, ok := index[group]
		if !ok {
			i = len(orders)
			index[group] = i
			orders = append(orders, transitOrder{key.Kind, key.Bill, map[string]bool{}})
		}
		orders[i].goods[key.Goods] = true
	}
	return orders, results
}

func (s *Server) closeChangeTransit(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	corp, user := purchaseOrderIdentity(login.LoginResult)
	if corp == "" || user == "" {
		detailFail(w, 403, "请重新登录以获取机构和操作人")
		return
	}
	var input struct {
		Rows []transitKey `json:"rows"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20))
	if dec.Decode(&input) != nil || dec.Decode(new(json.RawMessage)) != io.EOF || len(input.Rows) == 0 {
		detailFail(w, 400, "请选择要关闭的在途单")
		return
	}
	cookie, _ := r.Cookie(cookieName)
	defer func() { _ = s.Store.Update(cookie.Value, login) }()
	ctx := r.Context()
	id := r.PathValue("id")
	bill, err := s.SPD.DoJSON(ctx, login, http.MethodGet, changePath+"getById/"+url.PathEscape(id), nil)
	if err != nil || purchaseCloseRow(bill).text("id") != id || purchaseCloseRow(bill).text("hosId") != corp {
		detailFail(w, 409, "无法核对变更单所属机构，请刷新后重试")
		return
	}
	raw, err := s.changeTransit(ctx, login, bill)
	var current []purchaseCloseRow
	if err != nil || json.Unmarshal(raw, &current) != nil {
		detailFail(w, 502, "无法核对最新在途记录，未执行关闭")
		return
	}
	orders, results := selectedTransit(input.Rows, current)
	reason := "产品变更单 " + id + " 关闭在途"
	for _, order := range orders {
		if ctx.Err() != nil {
			return
		}
		if order.kind == transitApply {
			results = append(results, s.closeTransitApply(ctx, login, corp, order, reason)...)
		} else {
			results = append(results, s.closeTransitPurchase(ctx, login, cookie.Value, corp, user, order, reason)...)
		}
	}
	respond(w, 200, results)
}

// The original validity picker stores a calendar date, inclusive of that day.
const transitPurchaseQuery = `SELECT p.id,COALESCE(p.sub_pur_mode,p.pur_mode,''),COALESCE(p.status,''),
 (p.ext_datetime2 IS NULL OR p.ext_datetime2 < CURRENT_DATE),
 NOT EXISTS (SELECT 1 FROM purchase other WHERE other.purchase_company_id=p.purchase_company_id
 AND other.bill_id=p.bill_id AND other.flag=1 AND other.id<>p.id)
 FROM purchase p` + purchaseOrderScope + " AND p.bill_id=?"

func (s *Server) closeTransitPurchase(ctx context.Context, login *spd.Session, sessionID, corp, user string, o transitOrder, reason string) []transitResult {
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		return o.result("失败", "采购单数据库不可用")
	}
	var id, mode, status string
	var expired, unique bool
	qctx, cancel := context.WithTimeout(ctx, service.QueryTimeout)
	err := service.DB.QueryRowContext(qctx, transitPurchaseQuery, corp, user, user, o.bill).Scan(&id, &mode, &status, &expired, &unique)
	cancel()
	if errors.Is(err, sql.ErrNoRows) {
		return o.result("跳过", "未找到可操作的采购单")
	}
	if err != nil {
		return o.result("失败", "无法核对采购计划")
	}
	if !unique || id == "" {
		return o.result("跳过", "采购单号不唯一或缺少内部 ID")
	}
	if _, busy := s.purchaseOrderCloses.LoadOrStore(id, struct{}{}); busy {
		return o.result("跳过", "采购单正在关闭")
	}
	defer s.purchaseOrderCloses.Delete(id)
	switch mode {
	case "10":
		if !expired {
			return o.result("跳过", "低值采购计划仍有效")
		}
		if !slices.Contains(closablePurchaseStatuses, status) {
			return o.result("跳过", "采购单当前状态不可关闭")
		}
		code, message := s.closeSupplierPurchase(ctx, sessionID, corp, id, o.bill, reason)
		if code != http.StatusOK {
			return o.result("失败", message)
		}
		return o.result("成功", "低值采购已整单关闭")
	case "20":
		lines, err := s.purchaseLines(ctx, login, id, o.bill)
		if err != nil {
			return o.result("失败", "无法读取高值采购明细")
		}
		var matching []purchaseCloseRow
		for _, line := range lines {
			if line.canCloseLine() && o.goods[line.text("hosGoodsId")] {
				matching = append(matching, line)
			}
		}
		return o.closeLines(matching, "hosGoodsId", "高值采购", func(line purchaseCloseRow) string {
			_, message := s.submitPurchaseLine(ctx, login, line, reason)
			return message
		})
	default:
		return o.result("跳过", "不支持该采购方式")
	}
}

func (s *Server) applyLines(ctx context.Context, login *spd.Session, corp, bill string) ([]purchaseCloseRow, error) {
	res, err := s.SPD.DoJSON(ctx, login, http.MethodPost, applySubPath+"listVo/", map[string]string{"billId": bill})
	var lines []purchaseCloseRow
	if err != nil || purchaseCloseRow(res).text("code") != "0" || json.Unmarshal(res["data"], &lines) != nil || lines == nil {
		return nil, errors.New("无法读取请购明细")
	}
	seen := map[string]bool{}
	for _, line := range lines {
		id, hos := line.text("id"), line.text("hosId")
		if id == "" || seen[id] || line.text("billId") != bill || (hos != "" && hos != corp) {
			return nil, errors.New("无法唯一核对请购明细")
		}
		seen[id] = true
	}
	return lines, nil
}

func (s *Server) closeTransitApply(ctx context.Context, login *spd.Session, corp string, o transitOrder, reason string) []transitResult {
	key := "apply:" + o.bill
	if _, busy := s.purchaseOrderCloses.LoadOrStore(key, struct{}{}); busy {
		return o.result("跳过", "请购单正在关闭")
	}
	defer s.purchaseOrderCloses.Delete(key)
	lines, err := s.applyLines(ctx, login, corp, o.bill)
	if err != nil {
		return o.result("失败", err.Error())
	}
	var matching []purchaseCloseRow
	for _, line := range lines {
		switch line.text("subState") {
		case "", "20", "50", "70", "99":
			continue
		}
		if o.goods[line.text("goodsId")] && line.text("ableClose") == "1" {
			matching = append(matching, line)
		}
	}
	return o.closeLines(matching, "goodsId", "请购", func(line purchaseCloseRow) string {
		// applyListBuy submits the complete SPD row. closeDeptBuySub is a rejection action.
		payload := make(map[string]any, len(line)+4)
		for k, v := range line {
			payload[k] = v
		}
		payload["closeReason"] = reason
		payload["menuUrl"] = "applyListBuy"
		payload["operationName"] = "明细关闭"
		payload["menuVue"] = "views/unitPackage/deptartmentManagement/applyListBuy.vue"
		res, err := s.SPD.DoJSON(ctx, login, http.MethodPost, applyClosePath, payload)
		code := purchaseCloseRow(res).text("code")
		if err != nil || code == "" {
			return "未能确认请购关闭结果，请核对原站状态"
		}
		if code != "0" && code != "99" {
			if msg := strings.TrimSpace(purchaseCloseRow(res).text("msg")); msg != "" {
				return msg
			}
			return fmt.Sprintf("SPD 拒绝关闭请购明细（%s）", code)
		}
		updated, err := s.applyLines(ctx, login, corp, o.bill)
		if err != nil {
			return "提交后" + err.Error() + "，请核对原站状态"
		}
		for _, current := range updated {
			if current.text("id") != line.text("id") || current.text("goodsId") != line.text("goodsId") {
				continue
			}
			state := current.text("subState")
			if state == "99" {
				return ""
			}
			if state != "" {
				status := strings.TrimSpace(state + " " + current.text("subStateStr"))
				return fmt.Sprintf("请购明细 %s 回查未关闭（状态 %s）", line.text("id"), status)
			}
		}
		return "无法回查确认请购明细 " + line.text("id") + " 已关闭，请核对原站状态"
	})
}

func (o transitOrder) closeLines(lines []purchaseCloseRow, goodsKey, label string, submit func(purchaseCloseRow) string) []transitResult {
	var results []transitResult
	for _, line := range lines {
		goods := line.text(goodsKey)
		delete(o.goods, goods)
		result := transitResult{o.bill, goods, "成功", label + "明细已关闭"}
		if message := submit(line); message != "" {
			result.Status = "失败"
			result.Message = message
		}
		results = append(results, result)
	}
	for goods := range o.goods {
		results = append(results, transitResult{o.bill, goods, "跳过", "未找到可关闭的" + label + "明细"})
	}
	return results
}
