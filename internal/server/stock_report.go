package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/xlsx"
)

var stockKindsIn = map[string]string{"0": "手工入库", "1": "采购入库", "2": "请购入库", "3": "调拨入库", "4": "退货入库", "5": "计费退货", "6": "验收入库", "7": "消耗退货入库", "8": "科室拒收退货", "9": "期初入库", "10": "低值退费入库", "11": "试剂退费入库", "12": "三级库入库", "13": "三级库退货入中心库", "14": "三级库消耗退费入库", "15": "三级库调拨入库", "16": "移库上架", "17": "术间补货入库", "18": "术间消耗退货入库"}
var stockKindsOut = map[string]string{"40": "请购出库", "4040": "请购出库(非中心库)", "5050": "科室退货出库(退货至非中心库)", "10": "调拨出库", "20": "手工出库", "30": "科室出库", "50": "科室退货出库", "51": "中心库退货出库", "53": "中心库报损出库", "60": "定数包消耗出库", "65": "消耗出库", "70": "手术包领用出库", "85": "试剂消耗出库", "52": "科室高值退货至供应商", "80": "盘点出库", "54": "三级库出库(退回科室)", "55": "三级库出库(退回中心库)", "56": "三级库消耗出库", "57": "三级库调拨出库", "62": "术间消耗出库", "63": "术间退货出库", "100": "散件出库"}
var stockStatusIn = map[string]string{"0": "全部", "10": "已保存", "20": "已提交", "30": "已审核", "40": "已记账", "9": "期初入库"}
var stockStatusOut = map[string]string{"0": "保存", "90": "保存", "10": "提交", "20": "审核", "30": "记账", "40": "作废", "50": "驳回", "60": "入库", "70": "结算", "69": "部分入库", "61": "部分消耗", "62": "全部消耗"}

type stockFilter struct {
	Start        string   `json:"start_date"`
	End          string   `json:"end_date"`
	Departments  []string `json:"department_ids"`
	Goods        string   `json:"goods"`
	Supplier     string   `json:"supplier_id"`
	Manufacturer string   `json:"manufacturer"`
}

// Stock-list rows describe the lot; the batch or unique-code rows supply the actual quantity and price.
// The original queries in reference/原版查询SQL select by stock type (10=batch, 20=unique code).
func (f stockFilter) query(direction string) (string, []any, error) {
	start, e1 := time.Parse(time.DateOnly, f.Start)
	end, e2 := time.Parse(time.DateOnly, f.End)
	if e1 != nil || e2 != nil || end.Before(start) {
		return "", nil, errors.New("请选择有效的记账时间")
	}
	if direction != "in" && direction != "out" {
		return "", nil, errors.New("报表类型无效")
	}
	args := []any{f.Start, end.AddDate(0, 0, 1).Format(time.DateOnly)}
	where := "s.account_date >= ? AND s.account_date < ? AND s." + direction + "_org_id = ? AND s." + direction + "_stock_type IN (10,20) AND (b.id IS NOT NULL OR u.id IS NOT NULL)"
	args = append(args, deptimport.CorpID)
	supplierID := "l.prov_id"
	supplierName := "l.prov_name"
	certificate := "COALESCE(NULLIF(l.certificate_code,''),(SELECT pgi.certificate_code FROM prov_goods_hos pgh JOIN prov_goods_info pgi ON pgi.id=pgh.prov_goodsid WHERE pgh.his_code=g.code AND pgh.hos_id=g.hos_id AND pgh.flag=1 ORDER BY pgh.prov_goodsid LIMIT 1))"
	if direction == "in" {
		where += " AND s.in_stock_kind != 8 AND g.hos_id = s.in_org_id"
	} else {
		supplierID = "COALESCE(u.prov_id,b.prov_id,l.prov_id)"
		supplierName = "COALESCE(bci.cname,l.prov_name)"
		certificate = "COALESCE(NULLIF(l.certificate_code,''),(SELECT dbl.certificate_code FROM distr_bill_list dbl WHERE dbl.bill_id=COALESCE(u.goods_batch_id,b.goods_batch_id) AND dbl.hos_goods_id=l.goods_id AND dbl.batch_code=l.batch_code AND dbl.expdt_end_date=l.expdt_end_date AND (b.id IS NULL OR dbl.id=b.big_batch_code) ORDER BY dbl.id LIMIT 1))"
	}
	if word := strings.TrimSpace(f.Goods); word != "" {
		where += " AND (SUBSTRING_INDEX(l.goods_id,'-',-1) LIKE ? OR l.goods_name LIKE ? OR l.goods_gg LIKE ?)"
		like := "%" + word + "%"
		args = append(args, like, like, like)
	}
	if f.Supplier != "" {
		where += " AND " + supplierID + " = ?"
		args = append(args, f.Supplier)
	}
	if word := strings.TrimSpace(f.Manufacturer); word != "" {
		where += " AND l.mfrs_name LIKE ?"
		args = append(args, "%"+word+"%")
	}
	if len(f.Departments) > 0 {
		where += " AND s.in_dept_id IN (?" + strings.Repeat(",?", len(f.Departments)-1) + ")"
		for _, id := range f.Departments {
			args = append(args, id)
		}
	}
	query := fmt.Sprintf(`SELECT s.id AS row_id, l.goods_id AS full_goods_id, %[3]s AS prov_id, l.expdt_end_date AS expiry_time, s.bill_id AS bill, s.%[1]s_stock_kind AS kind,
 s.account_date AS account_date, s.%[1]s_dept_name AS dept, s.in_dept_name AS target,
 SUBSTRING_INDEX(l.goods_id,'-',-1) AS goods_id, MAX(l.goods_name) AS name, MAX(l.goods_gg) AS spec,
 MAX(l.mfrs_name) AS manufacturer, MAX(%[4]s) AS supplier,
 CASE WHEN s.pur_mode=16 AND s.sub_pur_mode=60 THEN '试剂单元包' ELSE CASE s.pur_mode WHEN 10 THEN '低值耗材' WHEN 15 THEN '定数包' WHEN 16 THEN '低值单元包' WHEN 20 THEN '高值耗材' WHEN 25 THEN '高值不备货' WHEN 30 THEN '办公用品' WHEN 35 THEN '捐赠' WHEN 40 THEN '手术包' WHEN 60 THEN '试剂' WHEN 70 THEN '护理包' ELSE CAST(s.pur_mode AS CHAR) END END AS mode,
 SUM(COALESCE(u.qty,b.qty)) AS qty,
 GROUP_CONCAT(DISTINCT COALESCE(NULLIF(u.unique_code,''),NULLIF(u.epc,'')) ORDER BY COALESCE(NULLIF(u.unique_code,''),NULLIF(u.epc,'')) SEPARATOR '，') AS epc,
 COALESCE(u.in_price,b.in_price) AS price, l.unit AS unit,
 SUM(COALESCE(u.qty,b.qty)*COALESCE(u.in_price,b.in_price)) AS amount,
 COALESCE((SELECT ename FROM sys_user_org WHERE user_id=s.filler ORDER BY id LIMIT 1),s.filler) AS filler,
 COALESCE((SELECT ename FROM sys_user_org WHERE user_id=s.auditor ORDER BY id LIMIT 1),s.auditor) AS auditor,
 s.status AS status,l.batch_code AS batch,DATE(l.expdt_end_date) AS expiry,MAX(%[5]s) AS certificate,l.certificate_code AS raw_certificate,
 MAX(g.icd_code) AS icd_code
 FROM %[1]s_stock s
 JOIN %[1]s_stock_list l ON l.pid=s.id
 LEFT JOIN %[1]s_stock_batch b ON b.pid=l.id AND s.%[1]s_stock_type=10
 LEFT JOIN %[1]s_stock_unique_code u ON u.pid=l.id AND s.%[1]s_stock_type=20
 LEFT JOIN hos_goods_info g ON g.id=l.goods_id
 LEFT JOIN bas_company_info bci ON bci.id=COALESCE(u.prov_id,b.prov_id,l.prov_id)
 WHERE %[2]s
 GROUP BY s.id,s.account_date,l.goods_id,%[3]s,COALESCE(u.in_price,b.in_price),l.unit,l.batch_code,l.expdt_end_date,l.certificate_code`, direction, where, supplierID, supplierName, certificate)
	return query, args, nil
}

func stockColumns(direction string) ([]string, []string) {
	keys := []string{"bill", "kind", "account_date", "dept"}
	cols := []string{"单号", "类型", "记账时间", "入库科室"}
	if direction == "out" {
		cols[3] = "出库科室"
		cols = append(cols, "目标科室")
		keys = append(keys, "target")
	}
	keys = append(keys, "goods_id", "name", "spec", "manufacturer", "supplier", "mode", "qty", "epc", "price", "unit", "amount", "filler", "auditor", "status", "batch", "expiry", "certificate", "icd_code")
	cols = append(cols, "耗材ID", "名称", "规格", "厂家", "供应商", "物资类型", "数量", "唯一码", "单价", "单位", "总金额", "制单人", "审核人", "状态", "批号", "效期", "注册证号", "医保编码")
	return keys, cols
}

type stockQuerier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

type stockDay struct {
	Date  string
	Count int
}
type stockIndex struct {
	Token string
	Query string
	Args  []any
	Days  []stockDay
	Total int
}

// Keep only a count per accounting date. All report rows are queried in the database on demand.
func buildStockIndex(ctx context.Context, conn stockQuerier, query string, args []any) (*stockIndex, error) {
	_, tail, _ := strings.Cut(query, "\n FROM ")
	// Counting only needs the grouped business keys, not the display-name joins.
	tail = strings.Replace(tail, "\n LEFT JOIN bas_company_info bci ON bci.id=COALESCE(u.prov_id,b.prov_id,l.prov_id)", "", 1)
	if !strings.Contains(tail, "g.hos_id = s.in_org_id") {
		tail = strings.Replace(tail, "\n LEFT JOIN hos_goods_info g ON g.id=l.goods_id", "", 1)
	}
	rows, err := conn.QueryContext(ctx, "SELECT day,COUNT(*) FROM (SELECT DATE(s.account_date) AS day FROM "+tail+") grouped GROUP BY day ORDER BY day DESC", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	idx := &stockIndex{Token: rand.Text(), Query: query, Args: args}
	for rows.Next() {
		var day stockDay
		if err = rows.Scan(&day.Date, &day.Count); err != nil {
			return nil, err
		}
		idx.Days = append(idx.Days, day)
		idx.Total += day.Count
	}
	return idx, rows.Err()
}

func (idx *stockIndex) page(ctx context.Context, conn stockQuerier, direction string, start, size int) ([]detailRow, error) {
	result := make([]detailRow, 0, size)
	for _, day := range idx.Days {
		if start >= day.Count {
			start -= day.Count
			continue
		}
		date, err := time.Parse(time.DateOnly, day.Date)
		if err != nil {
			return nil, err
		}
		args := append([]any{}, idx.Args...)
		args[0], args[1] = day.Date, date.AddDate(0, 0, 1).Format(time.DateOnly)
		count := min(size-len(result), day.Count-start)
		rows, err := readStockPage(ctx, conn, direction, idx.Query, args, start, count)
		if err != nil {
			return nil, err
		}
		if len(rows) != count {
			return nil, errors.New("查询结果已变更，请重新查询")
		}
		result = append(result, rows...)
		start = 0
		if len(result) == size {
			break
		}
	}
	return result, nil
}
func readStockPage(ctx context.Context, conn stockQuerier, direction, query string, args []any, start, size int) ([]detailRow, error) {
	rows, err := conn.QueryContext(ctx, query+" ORDER BY account_date DESC,row_id,full_goods_id,name,spec,manufacturer,prov_id,supplier,mode,price,unit,batch,expiry_time,raw_certificate LIMIT ? OFFSET ?", append(append([]any{}, args...), size, start)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	cells := make([]sql.NullString, len(cols))
	dest := make([]any, len(cols))
	for i := range cells {
		dest[i] = &cells[i]
	}
	result := make([]detailRow, 0, size)
	kinds, statuses := stockKindsIn, stockStatusIn
	if direction == "out" {
		kinds, statuses = stockKindsOut, stockStatusOut
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := detailRow{}
		for i, col := range cols {
			switch col {
			case "row_id", "full_goods_id", "prov_id", "expiry_time", "raw_certificate":
				continue
			case "target":
				if direction == "in" {
					continue
				}
			}
			if !cells[i].Valid {
				row[col] = nil
				continue
			}
			v := cells[i].String
			switch col {
			case "kind":
				if label := kinds[v]; label != "" {
					v = label
				}
			case "status":
				if label := statuses[v]; label != "" {
					v = label
				}
			}
			row[col] = v
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s *Server) stockReport(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Filters *stockFilter `json:"filters"`
		Token   string       `json:"query_id"`
		Page    int          `json:"page"`
		Size    int          `json:"page_size"`
	}
	service, session := s.detailRequest(w, r, &input)
	if service == nil {
		return
	}
	direction := r.PathValue("direction")
	if direction != "in" && direction != "out" {
		detailFail(w, 400, "报表类型无效")
		return
	}
	exporting := strings.HasSuffix(r.URL.Path, "/export")
	if !exporting && (input.Page < 1 || input.Size < 1 || input.Size > detailBatch) {
		detailFail(w, 400, "分页参数无效")
		return
	}
	key := session + ":" + direction
	var idx *stockIndex
	var query string
	var args []any
	var err error
	if input.Filters != nil {
		query, args, err = input.Filters.query(direction)
		if err != nil {
			detailFail(w, 400, err.Error())
			return
		}
	} else {
		value, ok := s.stockIndexes.Load(key)
		if !ok || value.(*stockIndex).Token != input.Token {
			detailFail(w, 409, "查询已过期，请重新查询报表")
			return
		}
		idx = value.(*stockIndex)
		query, args = idx.Query, idx.Args
	}
	if exporting {
		select {
		case s.exportSlots <- struct{}{}:
			defer func() { <-s.exportSlots }()
		default:
			detailFail(w, 429, "有导出任务正在执行，请稍后重试")
			return
		}
	}
	controller := http.NewResponseController(w)
	_ = controller.SetWriteDeadline(time.Now().Add(380 * time.Second))
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	conn, err := service.DB.Conn(ctx)
	if err != nil {
		cancel()
		detailFail(w, 503, "耗材数据库不可用")
		return
	}
	defer conn.Close()
	_, err = conn.ExecContext(ctx, "SET SESSION group_concat_max_len = 1048576")
	cancel()
	if err != nil {
		detailFail(w, 503, "唯一码查询初始化失败")
		return
	}
	defer func() {
		reset, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_, _ = conn.ExecContext(reset, "SET SESSION group_concat_max_len = DEFAULT")
	}()
	var reader stockQuerier = conn
	if exporting || idx == nil {
		// A repeatable read snapshot keeps the initial counts and reads consistent. Exports hold it until the workbook is complete.
		tx, err := conn.BeginTx(r.Context(), &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
		if err != nil {
			detailFail(w, 503, "无法建立报表查询快照")
			return
		}
		defer tx.Rollback()
		reader = tx
		countCtx, done := context.WithTimeout(r.Context(), service.ExportTimeout)
		idx, err = buildStockIndex(countCtx, reader, query, args)
		done()
		if err != nil {
			log.Printf("库存报表计数: %v", err)
			detailFail(w, 503, "库存报表查询失败，请缩小范围后重试")
			return
		}
	}
	if !exporting {
		if input.Page > max(1, (idx.Total+input.Size-1)/input.Size) {
			detailFail(w, 400, "页码超出范围")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
		defer cancel()
		start := (input.Page - 1) * input.Size
		rows, err := idx.page(ctx, reader, direction, start, min(input.Size, idx.Total-start))
		if err != nil {
			log.Printf("库存报表读取: %v", err)
			detailFail(w, 503, "库存报表读取失败，请重新查询")
			return
		}
		if input.Filters != nil {
			s.stockIndexes.Store(key, idx)
			time.AfterFunc(30*time.Minute, func() { s.stockIndexes.CompareAndDelete(key, idx) })
		}
		respond(w, 200, map[string]any{"rows": rows, "total": idx.Total, "query_id": idx.Token})
		return
	}
	if idx.Total == 0 {
		detailFail(w, 400, "没有可导出的数据")
		return
	}
	progress := s.startReportProgress(r, session, idx.Total)
	defer progress.close()
	keys, cols := stockColumns(direction)
	cols = append([]string{"序号"}, cols...)
	title := "SPD入库明细表"
	if direction == "out" {
		title = "SPD出库明细表"
	}
	s.sendWorkbook(w, title, func(file io.Writer) error {
		return xlsx.WritePaged(file, cols, idx.Total, detailBatch, 0, func(start, size int) ([][]string, error) {
			_ = controller.SetWriteDeadline(time.Now().Add(service.ExportTimeout + 30*time.Second))
			batch, cancel := context.WithTimeout(r.Context(), service.ExportTimeout)
			defer cancel()
			rows, err := idx.page(batch, reader, direction, start, size)
			if err != nil {
				return nil, err
			}
			if len(rows) != size {
				return nil, errors.New("查询结果已变更，请重新导出")
			}
			data := make([][]string, len(rows))
			for i, row := range rows {
				values := make([]string, len(cols))
				values[0] = strconv.Itoa(start + i + 1)
				for j, key := range keys {
					if row[key] != nil {
						values[j+1] = fmt.Sprint(row[key])
					}
				}
				data[i] = values
			}
			progress.update(start + len(rows))
			return data, nil
		})
	})
}
