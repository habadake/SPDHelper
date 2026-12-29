package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

type logisticsFilter struct {
	Kind        string   `json:"kind"`
	StockKind   string   `json:"stock_kind"`
	Start       string   `json:"start_date"`
	End         string   `json:"end_date"`
	Departments []string `json:"department_ids"`
	Supplier    string   `json:"supplier_id"`
	Bill        string   `json:"bill_id"`
	Goods       string   `json:"goods"`
}

type logisticsRow struct {
	ID       string `json:"id"`
	Kind     string `json:"in_stock_kind"`
	Dept     string `json:"dept_name"`
	Receiver string `json:"receiver"`
	Date     string `json:"audit_date"`
	GoodsID  string `json:"goods_id"`
	Name     string `json:"goods_name"`
	Spec     string `json:"goods_gg"`
	Unit     string `json:"unit"`
	Category string `json:"kind_name"`
	Supplier string `json:"prov_name"`
	Qty      string `json:"qty"`
	Price    string `json:"in_price"`
	Amount   string `json:"amount"`
}

// RPX uses signed codes for the stock type. The quantity sign depends on
// whether the movement is a return, independently of the stock table.
var logisticsBranches = []struct {
	kind, table, dept, label, condition, qty string
	codes                                    []string
}{
	{"1", "in", "in", "CASE s.in_stock_kind WHEN 10 THEN '采购入库' WHEN 30 THEN '手工入库' END",
		"s.in_stock_kind IN (10,30) AND s.status = 20", "sb.qty", []string{"10", "30"}},
	{"1", "out", "out", "'退货出库'", "s.out_stock_kind = 10 AND s.status = 20", "-sb.qty", []string{"-10"}},
	{"2", "out", "in", "CASE s.out_stock_kind WHEN 20 THEN '领用出库' WHEN 21 THEN '领用出库（无请领）' END",
		"s.out_stock_kind IN (20,21) AND s.status IN (20,30,60)", "sb.qty", []string{"-20", "-21"}},
	{"2", "in", "out", "'退还入库'", "s.in_stock_kind = 40 AND s.status = 20", "-sb.qty", []string{"40"}},
}

func (f logisticsFilter) query() (string, []any, error) {
	start, e1 := time.Parse(time.DateOnly, f.Start)
	end, e2 := time.Parse(time.DateOnly, f.End)
	if e1 != nil || e2 != nil || end.Before(start) {
		return "", nil, errors.New("请选择有效的时间范围，结束日期不能早于开始日期")
	}
	if f.Kind != "" && f.Kind != "1" && f.Kind != "2" {
		return "", nil, errors.New("出入库类型无效")
	}
	var parts []string
	var args []any
	validType := false
	for _, b := range logisticsBranches {
		if f.StockKind != "" && !slices.Contains(b.codes, f.StockKind) {
			continue
		}
		validType = true
		if f.Kind != "" && f.Kind != b.kind {
			continue
		}
		// The original department parameter only matches receiving departments
		// on issue bills. The other three branches require an empty parameter.
		isDepartmentIssue := b.kind == "2" && b.table == "out"
		if len(f.Departments) > 0 && !isDepartmentIssue {
			continue
		}
		receiver := "''"
		requisitionJoin := ""
		if isDepartmentIssue && f.StockKind != "-21" {
			// SPD's sourceName is the requester's name on the source requisition.
			// A left join keeps issues whose original requisition is unavailable.
			receiver = "COALESCE(req.fillter,'')"
			requisitionJoin = "\nLEFT JOIN lmm_dept_buy_main req ON s.out_stock_kind = 20 AND req.id = s.source_bill_id"
		}
		// The SPD batch and category mapping tables have no indexes on the
		// join keys. MySQL's unlimited LIMIT prevents derived table merging,
		// allowing temporary indexes without dropping unmatched or duplicate rows.
		q := fmt.Sprintf(`SELECT s.id, %[1]s AS in_stock_kind, COALESCE(s.%[2]s_dept_name,'') AS dept_name, %[6]s AS receiver,
 DATE_FORMAT(IFNULL(s.audit_date,s.fill_date),'%%Y-%%m-%%d %%T') AS audit_date,
 COALESCE(sb.goods_id,'') AS goods_id, COALESCE(gi.goods_name,''), COALESCE(gi.goods_gg,''), COALESCE(gi.unit,''),
 COALESCE(lkc.cname,''), COALESCE(bci.cname,''),
 %[3]s AS qty, sb.in_price, %[3]s * sb.in_price AS amount
FROM lmm_%[4]s_stock s%[7]s
LEFT JOIN (SELECT bill_id, goods_id, prov_id, qty, in_price
           FROM lmm_%[4]s_stock_batch LIMIT 18446744073709551615) sb ON s.id = sb.bill_id
LEFT JOIN lmm_goods_info gi ON sb.goods_id = gi.id
LEFT JOIN (SELECT goods_id, kind_code_id
           FROM lmm_kind_goods LIMIT 18446744073709551615) lkg ON gi.id = lkg.goods_id
LEFT JOIN lmm_kind_code lkc ON lkg.kind_code_id = lkc.id
LEFT JOIN bas_company_info bci ON sb.prov_id = bci.id
WHERE %[5]s
 AND IFNULL(s.audit_date,s.fill_date) >= ? AND IFNULL(s.audit_date,s.fill_date) < ?`, b.label, b.dept, b.qty, b.table, b.condition, receiver, requisitionJoin)
		args = append(args, f.Start, end.AddDate(0, 0, 1).Format(time.DateOnly))
		if f.StockKind != "" && len(b.codes) > 1 {
			q += " AND s." + b.table + "_stock_kind = ?"
			args = append(args, strings.TrimPrefix(f.StockKind, "-"))
		}
		if len(f.Departments) > 0 {
			q += " AND s.in_dept_id IN (?" + strings.Repeat(",?", len(f.Departments)-1) + ")"
			for _, id := range f.Departments {
				args = append(args, id)
			}
		}
		if f.Supplier != "" {
			q += " AND sb.prov_id = ?"
			args = append(args, f.Supplier)
		}
		if id := strings.TrimSpace(f.Bill); id != "" {
			q += " AND s.id LIKE ?"
			args = append(args, "%"+id+"%")
		}
		if word := strings.TrimSpace(f.Goods); word != "" {
			q += " AND (sb.goods_id LIKE ? OR gi.goods_name LIKE ? OR gi.goods_gg LIKE ?)"
			like := "%" + word + "%"
			args = append(args, like, like, like)
		}
		parts = append(parts, q)
	}
	if !validType {
		return "", nil, errors.New("单据类型无效")
	}
	if len(parts) == 0 {
		return "", nil, nil
	}
	return strings.Join(parts, "\nUNION ALL\n") + "\nORDER BY audit_date DESC, id DESC, goods_id", args, nil
}

func readLogistics(ctx context.Context, db *sql.DB, query string, args []any) ([]logisticsRow, error) {
	result := []logisticsRow{}
	if query == "" {
		return result, nil
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r logisticsRow
		var qty, price, amount sql.NullString
		if err := rows.Scan(&r.ID, &r.Kind, &r.Dept, &r.Receiver, &r.Date, &r.GoodsID, &r.Name, &r.Spec, &r.Unit, &r.Category, &r.Supplier, &qty, &price, &amount); err != nil {
			return nil, err
		}
		r.Qty, r.Price, r.Amount = qty.String, price.String, amount.String
		result = append(result, r)
	}
	return result, rows.Err()
}

func (s *Server) logistics(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	fail := func(status int, message string) { respond(w, status, map[string]string{"message": message}) }
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		fail(503, "后勤数据库不可用")
		return
	}
	var err error
	if r.Method == http.MethodGet {
		var suppliers []materials.Supplier
		suppliers, err = service.LogisticsSuppliers(r.Context())
		if err == nil {
			respond(w, 200, map[string]any{"suppliers": suppliers})
			return
		}
	} else {
		var f logisticsFilter
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&f) != nil {
			fail(400, "后勤报表查询条件无效")
			return
		}
		query, args, e := f.query()
		if e != nil {
			fail(400, e.Error())
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
		defer cancel()
		var rows []logisticsRow
		rows, err = readLogistics(ctx, service.DB, query, args)
		if err == nil {
			respond(w, 200, map[string]any{"rows": rows})
			return
		}
	}
	log.Printf("后勤报表查询失败 (%T)", err)
	fail(503, "后勤报表查询失败，请检查数据库连接或缩小查询范围后重试")
}
