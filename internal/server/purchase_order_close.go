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
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

const purchaseCloseListPath = "/spdHDIService/order/purchase/purchaseCloseList"
const purchaseClosePath = "/spdHDIService/order/purchase/getBatchclosePur"
const purchaseCloseBatchSize = 50
const purchaseCloseStreamType = "application/x-ndjson"

var closablePurchaseStatuses = []string{"20", "30", "40", "50"}

type purchaseCloseResult struct {
	Code    json.RawMessage `json:"code"`
	Message string          `json:"msg"`
	Data    json.RawMessage `json:"data"`
}

func (r purchaseCloseResult) succeeded() bool {
	return string(r.Code) == "0" || string(r.Code) == `"0"`
}

type purchaseCloseRow map[string]json.RawMessage

func (row purchaseCloseRow) text(key string) string {
	var text string
	if json.Unmarshal(row[key], &text) == nil {
		return text
	}
	var number json.Number
	_ = json.Unmarshal(row[key], &number)
	return number.String()
}

func (p *supplierProxy) purchaseClosePOST(ctx context.Context, sessionID string, login *spd.SupplierSession, path string, payload any) (purchaseCloseResult, error) {
	var result purchaseCloseResult
	req, err := spd.SupplierPOST(ctx, path, payload)
	if err != nil {
		return result, err
	}
	res, err := p.do(sessionID, req, login)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized, http.StatusFound, http.StatusSeeOther:
		return result, spd.ErrAuth
	case http.StatusForbidden:
		return result, errPurchaseCloseForbidden
	case http.StatusOK:
	default:
		return result, spd.ErrUnavailable
	}
	const limit = 8 << 20
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, &result) != nil || len(result.Code) == 0 || string(result.Code) == "null" {
		return result, spd.ErrUnavailable
	}
	return result, nil
}

var errPurchaseCloseForbidden = errors.New("供应商账号无权执行采购单关闭操作")

func (p *supplierProxy) readPurchaseCloseRow(ctx context.Context, sessionID string, login *spd.SupplierSession, corpID, id, billID string) (purchaseCloseRow, error) {
	const pageSize = 30
	var match purchaseCloseRow
	for page := 1; ; page++ {
		// The helper already selected the bill, so omit the supplier page's default age filter.
		result, err := p.purchaseClosePOST(ctx, sessionID, login, purchaseCloseListPath, map[string]any{
			"orderBy": "", "page": page, "rows": pageSize,
			"queryObject": map[string]any{
				"billId": billID, "purchaseComId": corpID, "statusList": closablePurchaseStatuses,
				"branchId": "", "provName": "", "status": "", "purMode": 1000, "purType": "", "sdate": nil, "edate": nil,
			},
		})
		if err != nil {
			return nil, err
		}
		var list struct {
			Rows  []purchaseCloseRow `json:"data"`
			Total int                `json:"total"`
		}
		if !result.succeeded() || json.Unmarshal(result.Data, &list) != nil {
			return nil, spd.ErrUnavailable
		}
		// SPD can return partial matches and may leave the internal ID null.
		for _, row := range list.Rows {
			if row.text("billId") != billID {
				continue
			}
			if match != nil {
				return nil, nil
			}
			match = row
		}
		if len(list.Rows) == 0 || page*pageSize >= list.Total {
			break
		}
	}
	switch string(match["id"]) {
	case "", "null", `""`:
		return match, nil
	default:
		if match.text("id") == id {
			return match, nil
		}
		return nil, nil
	}
}

func purchaseCloseFailure(err error, submitting bool) (int, string) {
	switch {
	case errors.Is(err, spd.ErrAuth):
		return http.StatusPreconditionRequired, "请在工作台登录 SPD 供应商平台后重试"
	case errors.Is(err, errPurchaseCloseForbidden):
		return http.StatusForbidden, errPurchaseCloseForbidden.Error()
	case submitting:
		return http.StatusBadGateway, "未能确认整单关闭结果，请查询采购单状态后再操作"
	default:
		return http.StatusBadGateway, "无法从 SPD 供应商平台查询可关闭的采购单，请稍后重试"
	}
}

const uniquePurchaseCloseBill = `NOT EXISTS (
		SELECT 1 FROM purchase other_purchase
		WHERE other_purchase.bill_id = p.bill_id AND other_purchase.purchase_company_id = p.purchase_company_id
		  AND other_purchase.flag = 1 AND other_purchase.id <> p.id
	)`

func readPurchaseCloseIdentity(ctx context.Context, db *sql.DB, corpID, userID, billID string) (id, status, mode string, uniqueBillID bool, err error) {
	err = db.QueryRowContext(ctx, `SELECT p.id, COALESCE(p.status, ''), `+uniquePurchaseCloseBill+`, COALESCE(p.sub_pur_mode, p.pur_mode, '')
FROM purchase p`+purchaseOrderScope+" AND p.bill_id = ?", corpID, userID, userID, billID).
		Scan(&id, &status, &uniqueBillID, &mode)
	return
}

func (s *Server) closePurchaseOrder(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	corpID, userID := purchaseOrderIdentity(login.LoginResult)
	if corpID == "" || userID == "" {
		respond(w, http.StatusForbidden, map[string]string{"message": "当前登录缺少采购单操作所需的机构或用户信息"})
		return
	}
	billID := r.PathValue("billID")
	lineID := r.PathValue("lineID")
	var input struct {
		ClosingReason string `json:"closingReason"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	if strings.TrimSpace(billID) == "" || utf8.RuneCountInString(billID) > 200 ||
		(lineID != "" && (strings.TrimSpace(lineID) == "" || utf8.RuneCountInString(lineID) > 200)) ||
		dec.Decode(&input) != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
		respond(w, http.StatusBadRequest, map[string]string{"message": "采购单关闭请求无效"})
		return
	}
	if utf8.RuneCountInString(input.ClosingReason) > 500 {
		respond(w, http.StatusBadRequest, map[string]string{"message": "关闭原因不能超过 500 个字符"})
		return
	}

	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"message": "采购单数据库连接未初始化"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	id, status, mode, uniqueBillID, err := readPurchaseCloseIdentity(ctx, service.DB, corpID, userID, billID)
	cancel()
	if errors.Is(err, sql.ErrNoRows) {
		respond(w, http.StatusNotFound, map[string]string{"message": "未找到可操作的采购单"})
		return
	}
	if err != nil {
		respond(w, http.StatusServiceUnavailable, map[string]string{"message": "无法核对采购单，请稍后重试"})
		return
	}
	if !uniqueBillID {
		respond(w, http.StatusConflict, map[string]string{"message": "当前机构有多张采购单使用该单号，无法确认应关闭的采购单"})
		return
	}
	if lineID != "" {
		if mode != "20" {
			respond(w, http.StatusConflict, map[string]string{"message": "仅高值采购计划支持关闭明细"})
			return
		}
	} else if !slices.Contains(closablePurchaseStatuses, status) {
		respond(w, http.StatusConflict, map[string]string{"message": "采购单当前状态无法整单关闭，请重新查询"})
		return
	}
	if _, busy := s.purchaseOrderCloses.LoadOrStore(id, struct{}{}); busy {
		respond(w, http.StatusConflict, map[string]string{"message": "该采购单正在关闭，请稍后查询状态"})
		return
	}
	defer s.purchaseOrderCloses.Delete(id)

	if lineID != "" {
		s.closePurchaseLine(w, r, login, id, billID, lineID, input.ClosingReason)
		return
	}

	cookie, _ := r.Cookie(cookieName)
	code, message := s.closeSupplierPurchase(r.Context(), cookie.Value, corpID, id, billID, input.ClosingReason)
	if code != http.StatusOK {
		detailFail(w, code, message)
		return
	}
	respond(w, http.StatusOK, map[string]string{"status": "70"})
}

type purchaseCloseCandidate struct {
	id  string
	row purchaseCloseRow
}

type purchaseBatchCloseResult struct {
	ClosedBillIDs []string `json:"closedBillIds"`
	Skipped       int      `json:"skipped"`
	Issue         string   `json:"issue,omitempty"`
	Remaining     int      `json:"remaining,omitempty"`
}

type purchaseBatchCloseProgress struct {
	Batch         int      `json:"batch"`
	TotalBatches  int      `json:"totalBatches"`
	BatchSize     int      `json:"batchSize"`
	TotalOrders   int      `json:"totalOrders"`
	Skipped       int      `json:"skipped"`
	ClosedBillIDs []string `json:"closedBillIds,omitempty"`
}

type purchaseBatchCloseError struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
}

type purchaseBatchCloseEvent struct {
	Progress *purchaseBatchCloseProgress `json:"progress,omitempty"`
	Result   *purchaseBatchCloseResult   `json:"result,omitempty"`
	Error    *purchaseBatchCloseError    `json:"error,omitempty"`
}

// Build the supplier close-list DTO in one scoped read per submission.
const purchaseBatchCloseRowsQuery = `
SELECT p.id, JSON_OBJECT(
	'billRelationJson', NULL, 'billType', NULL, 'id', NULL, 'billId', p.bill_id,
	'purchaseComId', NULL, 'purchaseComName', NULL, 'purDeptId', NULL, 'purDeptName', NULL,
	'recOrgId', NULL, 'recOrgCode', NULL, 'recOrgName', COALESCE(NULLIF(p.recieve_org_name, ''), o.cname),
	'provId', NULL, 'provName', p.prov_name, 'subProvId', NULL, 'subProvName', NULL, 'distrRelation', NULL,
	'fillter', p.fillter, 'fillterName', (SELECT MIN(NULLIF(fuo.ename, '')) FROM sys_user_org fuo WHERE fuo.user_id = p.fillter),
	'remark', p.remark, 'status', p.status, 'autitorId', NULL,
	'autitorName', COALESCE(NULLIF(p.auditor, ''),
		(SELECT MIN(NULLIF(auo.cname, '')) FROM sys_user_org auo WHERE auo.user_id = p.autitor_id)),
	'autitorSumRow', NULL, 'sumRow', NULL, 'sumAmount', p.sum_amount, 'sumTaxAmount', NULL,
	'purKind', NULL, 'purType', NULL, 'sdate', NULL, 'edate', NULL, 'hosLst', NULL,
	'fillDate', DATE_FORMAT(p.fill_date, '%Y-%m-%d %H:%i:%s'),
	'lastUpdateDt', DATE_FORMAT(p.last_update_datetime, '%Y-%m-%d %H:%i:%s'),
	'version', NULL, 'flag', NULL, 'purComCode', NULL, 'purComErpCode', NULL, 'purOrgCode', NULL,
	'purOrgCname', NULL, 'purOrgErpCode', NULL, 'purOrgScmCode', NULL, 'recOrgErpCode', NULL,
	'recOrgScmCode', NULL, 'provCode', NULL, 'provErpCode', NULL, 'subProvCode', NULL,
	'subProvErpCode', NULL, 'arrStatus', NULL, 'closingReason', '', 'ifConfirm', NULL, 'searchText', NULL,
	'recAddressId', NULL, 'recLinkman', NULL, 'recLinkmanPhone', NULL, 'recAddress', NULL,
	'purMode', p.pur_mode, 'lastArrivalDate', NULL, 'inSettlement', p.in_settlement, 'purchaseList', NULL,
	'subPurMode', NULL, 'branchId', p.branch_id, 'dealAuditorId', NULL, 'dealAuditorDate', NULL,
	'extInt2', NULL, 'overHour', NULL, 'statusList', NULL
)
FROM purchase p
LEFT JOIN sys_org o ON o.id = p.recieve_org_id` + purchaseOrderScope + "\n  AND " + uniquePurchaseCloseBill

func readPurchaseBatchCloseRows(ctx context.Context, db *sql.DB, corpID, userID string, billIDs []string) (map[string]purchaseCloseCandidate, error) {
	args := []any{corpID, userID, userID}
	for _, billID := range billIDs {
		args = append(args, billID)
	}
	query := purchaseBatchCloseRowsQuery + " AND p.bill_id IN (" + strings.TrimSuffix(strings.Repeat("?,", len(billIDs)), ",") + ")"
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	candidates := make(map[string]purchaseCloseCandidate, len(billIDs))
	for rows.Next() {
		var candidate purchaseCloseCandidate
		var raw []byte
		if err := rows.Scan(&candidate.id, &raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &candidate.row); err != nil {
			return nil, err
		}
		candidates[candidate.row.text("billId")] = candidate
	}
	return candidates, rows.Err()
}

func (s *Server) batchClosePurchaseOrders(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	corpID, userID := purchaseOrderIdentity(login.LoginResult)
	if corpID == "" || userID == "" {
		detailFail(w, http.StatusForbidden, "当前登录缺少采购单操作所需的机构或用户信息")
		return
	}
	var input struct {
		BillIDs       []string `json:"billIds"`
		ClosingReason string   `json:"closingReason"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20))
	if dec.Decode(&input) != nil || dec.Decode(new(json.RawMessage)) != io.EOF || len(input.BillIDs) == 0 {
		detailFail(w, http.StatusBadRequest, "批量关闭采购单请求无效")
		return
	}
	billIDs := make([]string, 0, len(input.BillIDs))
	seen := make(map[string]struct{}, len(input.BillIDs))
	for _, billID := range input.BillIDs {
		if strings.TrimSpace(billID) == "" || utf8.RuneCountInString(billID) > 200 {
			detailFail(w, http.StatusBadRequest, "采购单号无效")
			return
		}
		if _, duplicate := seen[billID]; !duplicate {
			seen[billID] = struct{}{}
			billIDs = append(billIDs, billID)
		}
	}
	if utf8.RuneCountInString(input.ClosingReason) > 500 {
		detailFail(w, http.StatusBadRequest, "关闭原因不能超过 500 个字符")
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		detailFail(w, http.StatusServiceUnavailable, "采购单数据库连接未初始化")
		return
	}

	ctx := r.Context()
	result := purchaseBatchCloseResult{ClosedBillIDs: []string{}, Skipped: len(input.BillIDs) - len(billIDs)}
	cookie, _ := r.Cookie(cookieName)
	supplierLogin, code, message := s.supplierPurchaseCloseSession(cookie.Value, corpID)
	if code != http.StatusOK {
		detailFail(w, code, message)
		return
	}
	streaming := r.Header.Get("Accept") == purchaseCloseStreamType
	if streaming {
		w.Header().Set("Content-Type", purchaseCloseStreamType)
	}
	controller := http.NewResponseController(w)
	encoder := json.NewEncoder(w)
	send := func(event purchaseBatchCloseEvent) error {
		if err := encoder.Encode(event); err != nil {
			return err
		}
		return controller.Flush()
	}
	totalBatches := (len(billIDs) + purchaseCloseBatchSize - 1) / purchaseCloseBatchSize
	var lastClosed []string
	// Each supplier POST contains up to 50 complete purchase orders in one JSON array.
	for start := 0; start < len(billIDs); start += purchaseCloseBatchSize {
		if ctx.Err() != nil {
			return
		}
		end := min(start+purchaseCloseBatchSize, len(billIDs))
		group := billIDs[start:end]
		batchNumber := start/purchaseCloseBatchSize + 1
		if streaming {
			_ = controller.SetWriteDeadline(time.Now().Add(service.QueryTimeout + s.supplier.client.Timeout + 15*time.Second))
			if err := send(purchaseBatchCloseEvent{Progress: &purchaseBatchCloseProgress{
				Batch: batchNumber, TotalBatches: totalBatches, BatchSize: len(group), TotalOrders: len(billIDs),
				Skipped: result.Skipped, ClosedBillIDs: lastClosed,
			}}); err != nil {
				return
			}
		}
		lastClosed = nil
		queryCtx, cancel := context.WithTimeout(ctx, service.QueryTimeout)
		candidates, err := readPurchaseBatchCloseRows(queryCtx, service.DB, corpID, userID, group)
		cancel()
		if err != nil {
			if !streaming && start == 0 {
				detailFail(w, http.StatusServiceUnavailable, "无法读取待关闭采购单，请稍后重试")
				return
			}
			result.Issue = fmt.Sprintf("无法读取第 %d 批采购单，请稍后重试。", batchNumber)
			result.Remaining = len(billIDs) - start
			break
		}
		var rows []purchaseCloseRow
		var submittedBillIDs []string
		for _, billID := range group {
			candidate, found := candidates[billID]
			if !found {
				continue
			}
			if _, busy := s.purchaseOrderCloses.LoadOrStore(candidate.id, struct{}{}); busy {
				continue
			}
			defer s.purchaseOrderCloses.Delete(candidate.id)
			rows = append(rows, candidate.row)
			submittedBillIDs = append(submittedBillIDs, billID)
		}
		result.Skipped += len(group) - len(rows)
		if len(rows) == 0 {
			continue
		}
		code, message := s.submitSupplierPurchaseClose(ctx, cookie.Value, supplierLogin, rows, input.ClosingReason)
		if len(result.ClosedBillIDs) == 0 && code == http.StatusPreconditionRequired {
			if streaming {
				_ = send(purchaseBatchCloseEvent{Error: &purchaseBatchCloseError{Status: code, Message: message}})
			} else {
				detailFail(w, code, message)
			}
			return
		}
		if code != http.StatusOK {
			result.Issue = fmt.Sprintf("第 %d 批关闭未确认（%d 张）。%s。请重新查询采购单状态。", batchNumber, len(rows), message)
			result.Remaining = len(billIDs) - end
			break
		}
		result.ClosedBillIDs = append(result.ClosedBillIDs, submittedBillIDs...)
		lastClosed = submittedBillIDs
	}
	if streaming {
		_ = send(purchaseBatchCloseEvent{Result: &result})
		return
	}
	respond(w, http.StatusOK, result)
}

func (s *Server) closeSupplierPurchase(ctx context.Context, sessionID, corpID, id, billID, reason string) (int, string) {
	supplierLogin, code, message := s.supplierPurchaseCloseSession(sessionID, corpID)
	if code != http.StatusOK {
		return code, message
	}
	row, err := s.supplier.readPurchaseCloseRow(ctx, sessionID, supplierLogin, corpID, id, billID)
	if err != nil {
		return purchaseCloseFailure(err, false)
	}
	if row == nil || !slices.Contains(closablePurchaseStatuses, row.text("status")) {
		return http.StatusConflict, "SPD 供应商平台未返回该采购单的可关闭记录，请重新查询状态"
	}
	return s.submitSupplierPurchaseClose(ctx, sessionID, supplierLogin, []purchaseCloseRow{row}, reason)
}

func (s *Server) supplierPurchaseCloseSession(sessionID, corpID string) (*spd.SupplierSession, int, string) {
	supplierLogin, err := s.Store.Supplier(sessionID)
	if err != nil || supplierLogin.Tag == "" {
		code, message := purchaseCloseFailure(spd.ErrAuth, false)
		return nil, code, message
	}
	var supplierProfile struct {
		CorpID string `json:"corpId"`
	}
	if json.Unmarshal(supplierLogin.Profile, &supplierProfile) != nil || supplierProfile.CorpID != corpID {
		return nil, http.StatusForbidden, "SPD 供应商平台登录机构与采购单所属机构不一致"
	}
	return supplierLogin, http.StatusOK, ""
}

func (s *Server) submitSupplierPurchaseClose(ctx context.Context, sessionID string, supplierLogin *spd.SupplierSession, rows []purchaseCloseRow, reason string) (int, string) {
	current, err := s.Store.Supplier(sessionID)
	if err != nil || current.BrowserTag() != supplierLogin.BrowserTag() {
		return purchaseCloseFailure(spd.ErrAuth, false)
	}
	// getBatchclosePur receives supplier list DTOs, including null fields and numeric statuses.
	closingReason, _ := json.Marshal(reason)
	for _, row := range rows {
		row["closingReason"] = closingReason
	}
	result, err := s.supplier.purchaseClosePOST(ctx, sessionID, current, purchaseClosePath, rows)
	if err != nil {
		return purchaseCloseFailure(err, true)
	}
	if !result.succeeded() {
		message := strings.TrimSpace(result.Message)
		if message == "" {
			message = "SPD 供应商平台拒绝关闭该采购单，请重新查询状态"
		}
		return http.StatusConflict, message
	}
	return http.StatusOK, ""
}

const purchaseServicePath = "/spdHERPService/order/purchase/"

// SPD reports receipts in hospital units. Confirmation and shipment do not
// consume the remaining quantity, even when the order status has changed.
func (line purchaseCloseRow) canCloseLine() bool {
	if line == nil || line.text("status") == "30" {
		return false
	}
	ordered, err := strconv.ParseFloat(line.text("hosPurQty"), 64)
	received, receiveErr := strconv.ParseFloat(line.text("receiveHosQty"), 64)
	return err == nil && receiveErr == nil && received >= 0 && received < ordered
}

// getPurchase supplies both the receipt quantities and the full line required
// by closePurchaseList. Keep the original types and index by line ID, not goods ID.
func (s *Server) purchaseLines(ctx context.Context, login *spd.Session, id, billID string) (map[string]purchaseCloseRow, error) {
	result, err := s.SPD.DoJSON(ctx, login, http.MethodGet, purchaseServicePath+"getPurchase/"+url.PathEscape(billID), nil)
	if err != nil {
		return nil, err
	}
	var order purchaseCloseRow
	var lines []purchaseCloseRow
	if purchaseCloseRow(result).text("code") != "0" || json.Unmarshal(result["data"], &order) != nil ||
		order.text("billId") != billID || order.text("id") != id || json.Unmarshal(order["purchaseList"], &lines) != nil {
		return nil, spd.ErrUnavailable
	}
	byID := make(map[string]purchaseCloseRow, len(lines))
	for _, line := range lines {
		key := line.text("id")
		if _, duplicate := byID[key]; duplicate || line.text("billId") != id || key == "" {
			byID[key] = nil
			continue
		}
		line["mainStatus"] = order["status"]
		byID[key] = line
	}
	return byID, nil
}

func (s *Server) closePurchaseLine(w http.ResponseWriter, r *http.Request, login *spd.Session, id, billID, lineID, reason string) {
	ctx := r.Context()
	lines, err := s.purchaseLines(ctx, login, id, billID)
	if errors.Is(err, spd.ErrAuth) {
		s.upstreamError(w, err)
		return
	}
	if err != nil {
		respond(w, http.StatusBadGateway, map[string]string{"message": "无法从 SPD 读取采购明细，请稍后重试"})
		return
	}
	line := lines[lineID]
	if !line.canCloseLine() {
		respond(w, http.StatusConflict, map[string]string{"message": "未找到尚未收满且未关闭的采购明细，请重新查询"})
		return
	}
	code, message := s.submitPurchaseLine(ctx, login, line, reason)
	if code != http.StatusOK {
		detailFail(w, code, message)
		return
	}
	respond(w, http.StatusOK, map[string]string{"status": "30"})
}

func (s *Server) submitPurchaseLine(ctx context.Context, login *spd.Session, line purchaseCloseRow, reason string) (int, string) {
	line["remark"], _ = json.Marshal(reason)
	result, err := s.SPD.DoJSON(ctx, login, http.MethodPost, purchaseServicePath+"closePurchaseList", line)
	if errors.Is(err, spd.ErrAuth) {
		return http.StatusUnauthorized, "SPD 登录状态已失效，请重新登录"
	}
	code := purchaseCloseRow(result).text("code")
	if err != nil || code == "" {
		return http.StatusBadGateway, "未能确认明细关闭结果，请重新查询状态后再操作"
	}
	if code != "0" {
		message := strings.TrimSpace(purchaseCloseRow(result).text("msg"))
		if message == "" {
			message = "SPD 拒绝关闭该明细，请重新查询状态"
		}
		return http.StatusConflict, message
	}
	return http.StatusOK, ""
}
