package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

type purchaseOrderFilter struct {
	BillID    string `json:"billId"`
	ProvName  string `json:"provName"`
	ProvID    string `json:"provId"`
	PurMode   string `json:"purMode"`
	Status    string `json:"status"`
	StartDate string `json:"startDate"`
	EndDate   string `json:"endDate"`
	GoodsName string `json:"goodsName"`
	GoodsGg   string `json:"goodsGg"`
}

type purchaseOrder struct {
	BillID      string `json:"billId"`
	Status      string `json:"status"`
	Deadline    string `json:"extDatetime2"`
	PurMode     string `json:"purMode"`
	RecStocName string `json:"recStocName"`
	ProvName    string `json:"provName"`
	SumAmount   string `json:"sumAmount"`
	FillterName string `json:"fillterName"`
	FillDate    string `json:"fillDate"`
	Auditor     string `json:"auditor"`
	AuditDate   string `json:"auditDate"`
	Remark      string `json:"remark"`
}

type purchaseOrderLine struct {
	ReceivedQty string `json:"receiveHosQty"`
	CanClose    bool   `json:"canClose"`
	RowNumber   string `json:"rowNumber"`
	ID          string `json:"id"`
	Status      string `json:"status"`
	GoodsID     string `json:"hosGoodsId"`
	GoodsName   string `json:"hosGoodsName"`
	GeneralName string `json:"generalName"`
	GoodsGg     string `json:"goodsGg"`
	MiGg        string `json:"miGg"`
	MiType      string `json:"miType"`
	Price       string `json:"hosPrice"`
	PkgQty      string `json:"hosPkgQty"`
	PkgPerQty   string `json:"pkgPerQty"`
	PurQty      string `json:"hosPurQty"`
	Unit        string `json:"hosUnit"`
	ConfirmQty  string `json:"confirmQty"`
	Amount      string `json:"purAmount"`
	Brand       string `json:"brand"`
	MfrsName    string `json:"mfrsName"`
	SubProvName string `json:"subProvName"`
	ICDCode     string `json:"icdCode"`
	Remark      string `json:"remark"`
}

type purchaseOrderHeader struct {
	PurMode      string `json:"purMode"`
	BillID       string `json:"billId"`
	Status       string `json:"status"`
	PurKind      string `json:"purKind"`
	ProvName     string `json:"provName"`
	SubProvName  string `json:"subProvName"`
	PurchaseOrg  string `json:"purchaseOrg"`
	PurchaseDept string `json:"purchaseDept"`
	ReceiveDept  string `json:"receiveDept"`
	FillDate     string `json:"fillDate"`
	FillterName  string `json:"fillterName"`
	Deadline     string `json:"extDatetime2"`
	Quantity     string `json:"quantity"`
	SumAmount    string `json:"sumAmount"`
	Settlement   string `json:"settlement"`
	Remark       string `json:"remark"`
}

type purchaseOrderDetail struct {
	id             string
	ReceiptWarning string              `json:"receiptWarning,omitempty"`
	Header         purchaseOrderHeader `json:"header"`
	PurchaseList   []purchaseOrderLine `json:"purchaseList"`
}

func (d *purchaseOrderDetail) applyReceipts(lines map[string]purchaseCloseRow) {
	for i := range d.PurchaseList {
		line := &d.PurchaseList[i]
		source := lines[line.ID]
		if source == nil || source.text("receiveHosQty") == "" || source.text("hosPurQty") == "" {
			d.ReceiptWarning = "部分明细未获取到 SPD 收货数量，请重新查询后再关闭。"
			continue
		}
		line.ReceivedQty = source.text("receiveHosQty")
		line.PurQty = source.text("hosPurQty")
		line.Status = source.text("status")
		line.CanClose = source.canCloseLine()
	}
}

func purchaseOrderIdentity(raw json.RawMessage) (corpID, userID string) {
	var profile struct {
		Data struct {
			CorpID string `json:"corpId"`
			UserID string `json:"userId"`
		}
	}
	if json.Unmarshal(raw, &profile) != nil {
		return "", ""
	}
	return profile.Data.CorpID, profile.Data.UserID
}

// Apply the supplier visibility rule used by the original purchase list.
const purchaseOrderScope = `
WHERE p.purchase_company_id = ? AND p.flag = 1
  AND CASE
    WHEN (SELECT val FROM sys_config WHERE ename = 'isDataFilter') = 'true'
      AND EXISTS (SELECT 1 FROM prov_dept_user_relation WHERE user_id = ?)
    THEN (SELECT COUNT(*) FROM prov_dept_user_relation WHERE user_id = ? AND prov_id = p.prov_id)
    ELSE 1 END = 1`

const purchaseOrderHeaderQuery = `
SELECT p.id, p.bill_id, COALESCE(p.sub_pur_mode, p.pur_mode, ''), COALESCE(p.status, ''), COALESCE(p.pur_kind, ''),
       COALESCE(p.prov_name, ''), COALESCE(p.sub_prov_name, ''), COALESCE(c.cname, ''),
       COALESCE(buy.cname, ''), COALESCE(NULLIF(p.recieve_org_name, ''), rec.cname, ''),
       COALESCE(p.fill_date, ''),
       COALESCE((SELECT MIN(NULLIF(fuo.ename, '')) FROM sys_user_org fuo WHERE fuo.user_id = p.fillter), ''),
       COALESCE(p.ext_datetime2, ''),
       COALESCE((SELECT SUM(pl.hos_pur_qty) FROM purchase_list pl WHERE pl.bill_id = p.id), 0),
       COALESCE((SELECT SUM(pl.hos_price * pl.hos_pur_qty) FROM purchase_list pl WHERE pl.bill_id = p.id),
                p.sum_amount, 0),
       COALESCE(p.in_settlement, ''), COALESCE(p.remark, '')
FROM purchase p
LEFT JOIN bas_company_info c ON c.id = p.purchase_company_id
LEFT JOIN sys_org buy ON buy.id = p.purchase_dept_id
LEFT JOIN sys_org rec ON rec.id = p.recieve_org_id` + purchaseOrderScope + " AND p.bill_id = ?"

const purchaseOrderColumns = `
SELECT p.bill_id, COALESCE(p.status, ''), COALESCE(p.ext_datetime2, ''),
       COALESCE(p.sub_pur_mode, p.pur_mode, ''),
       COALESCE((SELECT MIN(NULLIF(si.stoc_name, '')) FROM stoc_info si WHERE si.dept_id = p.recieve_org_id),
                NULLIF(p.recieve_org_name, ''), o.cname, ''),
       COALESCE(p.prov_name, ''),
       COALESCE((SELECT SUM(pl.hos_price * pl.hos_pur_qty) FROM purchase_list pl WHERE pl.bill_id = p.id),
                p.sum_amount, 0),
       COALESCE((SELECT MIN(NULLIF(fuo.ename, '')) FROM sys_user_org fuo WHERE fuo.user_id = p.fillter), ''),
       COALESCE(p.fill_date, ''),
       COALESCE(NULLIF(p.auditor, ''),
                (SELECT MIN(NULLIF(auo.cname, '')) FROM sys_user_org auo WHERE auo.user_id = p.autitor_id), ''),
       COALESCE(p.audit_date, ''), COALESCE(p.remark, '')
FROM purchase p
LEFT JOIN sys_org o ON o.id = p.recieve_org_id`

const purchaseOrderLineQuery = `
SELECT pl.id, COALESCE(pl.row_number, ''), COALESCE(pl.status, ''), COALESCE(pl.hos_goods_id, ''), COALESCE(pl.hos_goods_name, ''), COALESCE(hgi.general_name, ''),
       COALESCE(vg.goods_gg, hgi.goods_gg, ''), COALESCE(hgi.mi_gg, ''), COALESCE(hgi.mi_type, ''),
       COALESCE(pl.hos_price, ''), COALESCE(pl.hos_pkg_qty, ''), COALESCE(pl.pkg_per_qty, ''),
       COALESCE(pl.hos_pur_qty, ''), COALESCE(pl.hos_unit, ''),
       COALESCE((SELECT SUM(pcn.qty) FROM purconfirm_list pcn
                 WHERE pcn.pur_bill_id = pl.bill_id AND pcn.pur_bill_rownum = pl.row_number), 0),
       COALESCE(pl.pur_amount, ''), COALESCE(vg.brand, hgi.brand, ''),
       COALESCE(vg.mfrs_name, hgi.hos_mfrs_name, ''), COALESCE(bci.cname, pl.prov_name, ''),
       COALESCE(hgi.icd_code, ''), COALESCE(pl.remark, '')
FROM purchase_list pl
LEFT JOIN hos_goods_info hgi ON hgi.id = pl.hos_goods_id
LEFT JOIN v_pro_hos_goodsinfo vg ON vg.id = pl.hos_goods_id AND vg.hos_id = ?
LEFT JOIN bas_company_info bci ON bci.id = pl.prov_id
WHERE pl.bill_id = ?
ORDER BY pl.row_number, pl.id`

func (f purchaseOrderFilter) query(corpID, userID string) (string, []any, error) {
	switch f.PurMode {
	case "", "10", "20", "60":
	default:
		return "", nil, errors.New("物资类型无效")
	}
	switch f.Status {
	case "", "4", "5", "10", "11", "15", "20", "30", "40", "50", "60", "70":
	default:
		return "", nil, errors.New("采购单状态无效")
	}
	if f.StartDate != "" && f.EndDate != "" && f.StartDate > f.EndDate {
		return "", nil, errors.New("制单开始日期不能晚于结束日期")
	}

	query := purchaseOrderColumns + purchaseOrderScope
	args := []any{corpID, userID, userID}
	add := func(clause string, values ...any) {
		query += "\n  AND " + clause
		args = append(args, values...)
	}
	escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	contains := func(value string) string { return "%" + escape.Replace(value) + "%" }
	for _, field := range []*string{&f.BillID, &f.ProvName, &f.ProvID, &f.GoodsName, &f.GoodsGg} {
		*field = strings.TrimSpace(*field)
		if len([]rune(*field)) > 200 {
			return "", nil, errors.New("查询关键字不能超过 200 个字符")
		}
	}
	if f.BillID != "" {
		add("p.bill_id LIKE ? ESCAPE '!'", contains(f.BillID))
	}
	if f.ProvName != "" {
		add("p.prov_name LIKE ? ESCAPE '!'", contains(f.ProvName))
	}
	if f.ProvID != "" {
		add("p.prov_id = ?", f.ProvID)
	}
	if f.PurMode != "" {
		add("COALESCE(p.sub_pur_mode, p.pur_mode) = ?", f.PurMode)
	}
	if f.Status != "" {
		add("p.status = ?", f.Status)
	}
	if f.StartDate != "" {
		if _, err := time.Parse(time.DateOnly, f.StartDate); err != nil {
			return "", nil, errors.New("制单开始日期无效")
		}
		add("p.fill_date >= ?", f.StartDate)
	}
	if f.EndDate != "" {
		end, err := time.Parse(time.DateOnly, f.EndDate)
		if err != nil {
			return "", nil, errors.New("制单结束日期无效")
		}
		add("p.fill_date < DATE_ADD(?, INTERVAL 1 DAY)", end.Format(time.DateOnly))
	}
	if f.GoodsName != "" || f.GoodsGg != "" {
		clause := `EXISTS (SELECT 1 FROM purchase_list pl
			LEFT JOIN hos_goods_info hgi ON hgi.id = pl.hos_goods_id
			WHERE pl.bill_id = p.id`
		var productArgs []any
		if f.GoodsName != "" {
			clause += ` AND (pl.hos_goods_id LIKE ? ESCAPE '!' OR pl.hos_goods_name LIKE ? ESCAPE '!'
			                OR hgi.general_name LIKE ? ESCAPE '!')`
			value := contains(f.GoodsName)
			productArgs = append(productArgs, value, value, value)
		}
		if f.GoodsGg != "" {
			clause += ` AND (hgi.goods_gg LIKE ? ESCAPE '!' OR hgi.mi_gg LIKE ? ESCAPE '!'
			                OR hgi.mi_type LIKE ? ESCAPE '!')`
			value := contains(f.GoodsGg)
			productArgs = append(productArgs, value, value, value)
		}
		add(clause+")", productArgs...)
	}
	return query + "\nORDER BY p.fill_date DESC, p.id DESC", args, nil
}

func readPurchaseOrders(ctx context.Context, db *sql.DB, query string, args []any) ([]purchaseOrder, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []purchaseOrder{}
	for rows.Next() {
		var order purchaseOrder
		if err := rows.Scan(&order.BillID, &order.Status, &order.Deadline, &order.PurMode,
			&order.RecStocName, &order.ProvName, &order.SumAmount, &order.FillterName,
			&order.FillDate, &order.Auditor, &order.AuditDate, &order.Remark); err != nil {
			return nil, err
		}
		result = append(result, order)
	}
	return result, rows.Err()
}

func readPurchaseOrderSuppliers(ctx context.Context, db *sql.DB, corpID, userID string) ([]materials.Supplier, error) {
	rows, err := db.QueryContext(ctx, `
SELECT p.prov_id, COALESCE(MAX(NULLIF(c.cname, '')), MAX(NULLIF(p.prov_name, '')), p.prov_id) AS name
FROM purchase p
LEFT JOIN bas_company_info c ON c.id = p.prov_id`+purchaseOrderScope+`
  AND p.prov_id <> ''
GROUP BY p.prov_id
ORDER BY name, p.prov_id`, corpID, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	suppliers := []materials.Supplier{}
	for rows.Next() {
		var supplier materials.Supplier
		if err := rows.Scan(&supplier.ID, &supplier.Name); err != nil {
			return nil, err
		}
		suppliers = append(suppliers, supplier)
	}
	return suppliers, rows.Err()
}

func readPurchaseOrderDetail(ctx context.Context, db *sql.DB, corpID, userID, billID string) (*purchaseOrderDetail, error) {
	var detail purchaseOrderDetail
	h := &detail.Header
	err := db.QueryRowContext(ctx, purchaseOrderHeaderQuery, corpID, userID, userID, billID).Scan(
		&detail.id, &h.BillID, &h.PurMode, &h.Status, &h.PurKind, &h.ProvName, &h.SubProvName, &h.PurchaseOrg,
		&h.PurchaseDept, &h.ReceiveDept, &h.FillDate, &h.FillterName, &h.Deadline, &h.Quantity,
		&h.SumAmount, &h.Settlement, &h.Remark)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, purchaseOrderLineQuery, corpID, detail.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	detail.PurchaseList = []purchaseOrderLine{}
	for rows.Next() {
		var line purchaseOrderLine
		if err := rows.Scan(&line.ID, &line.RowNumber, &line.Status, &line.GoodsID, &line.GoodsName, &line.GeneralName, &line.GoodsGg, &line.MiGg,
			&line.MiType, &line.Price, &line.PkgQty, &line.PkgPerQty, &line.PurQty, &line.Unit, &line.ConfirmQty,
			&line.Amount, &line.Brand, &line.MfrsName, &line.SubProvName, &line.ICDCode, &line.Remark); err != nil {
			return nil, err
		}
		detail.PurchaseList = append(detail.PurchaseList, line)
	}
	return &detail, rows.Err()
}

func (s *Server) purchaseOrders(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	corpID, userID := purchaseOrderIdentity(login.LoginResult)
	if corpID == "" || userID == "" {
		respond(w, 403, map[string]string{"message": "当前登录缺少采购单查询所需的机构或用户信息"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, 503, map[string]string{"message": "采购单数据库连接未初始化"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	billID := r.PathValue("billID")
	var err error
	if r.Method == http.MethodGet && billID == "" {
		var suppliers []materials.Supplier
		suppliers, err = readPurchaseOrderSuppliers(ctx, service.DB, corpID, userID)
		if err == nil {
			respond(w, 200, map[string]any{"suppliers": suppliers})
			return
		}
	} else if billID != "" {
		var detail *purchaseOrderDetail
		detail, err = readPurchaseOrderDetail(ctx, service.DB, corpID, userID, billID)
		if errors.Is(err, sql.ErrNoRows) {
			respond(w, 404, map[string]string{"message": "未找到可查看的采购单"})
			return
		}
		if err == nil {
			if detail.Header.PurMode == "20" {
				lines, receiptErr := s.purchaseLines(r.Context(), login, detail.id, detail.Header.BillID)
				if receiptErr != nil {
					detail.ReceiptWarning = "未能获取 SPD 收货数量，请重新查询后再关闭明细。"
				} else {
					detail.applyReceipts(lines)
				}
			}
			respond(w, 200, detail)
			return
		}
	} else {
		var filter purchaseOrderFilter
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
		if decoder.Decode(&filter) != nil {
			respond(w, 400, map[string]string{"message": "采购单查询条件无效"})
			return
		}
		query, args, invalid := filter.query(corpID, userID)
		if invalid != nil {
			respond(w, 400, map[string]string{"message": invalid.Error()})
			return
		}
		var orders []purchaseOrder
		orders, err = readPurchaseOrders(ctx, service.DB, query, args)
		if err == nil {
			respond(w, 200, orders)
			return
		}
	}
	log.Printf("采购单查询失败 (%T)", err)
	respond(w, 503, map[string]string{"message": "采购单查询失败，请检查数据库连接或缩小查询范围后重试"})
}
