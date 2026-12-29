package server

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

//go:embed consumption_summary.sql
var consumptionSummarySQL string

type summaryFilter struct {
	Start        string   `json:"start_date"`
	End          string   `json:"end_date"`
	Departments  []string `json:"department_ids"`
	Goods        string   `json:"goods"`
	Mode         string   `json:"pur_mode"`
	Supplier     string   `json:"supplier_id"`
	Manufacturer string   `json:"manufacturer"`
	Charging     string   `json:"charging"`
	Volume       string   `json:"volume"`
}

func (f summaryFilter) query() (string, []any, error) {
	where, args, err := f.conditions(false)
	if err != nil {
		return "", nil, err
	}
	return strings.Replace(consumptionSummarySQL, "/* filters */", where, 1), args, nil
}

func (f summaryFilter) conditions(detail bool) (string, []any, error) {
	start, e1 := time.Parse(time.DateOnly, f.Start)
	end, e2 := time.Parse(time.DateOnly, f.End)
	if e1 != nil || e2 != nil || end.Before(start) {
		return "", nil, errors.New("请选择有效的消耗时间，结束日期不能早于开始日期")
	}
	args := []any{f.Start, end.AddDate(0, 0, 1).Format(time.DateOnly)}
	var filters []string
	if len(f.Departments) > 0 {
		filters = append(filters, "AND COALESCE(sui.operation_room, su.operation_room, t.out_dept_id) IN (?"+strings.Repeat(",?", len(f.Departments)-1)+")")
		for _, id := range f.Departments {
			args = append(args, id)
		}
	}
	if word := strings.TrimSpace(f.Goods); word != "" {
		if detail {
			// The detail RPX uses the name and specification at consumption time.
			filters = append(filters, "AND (SUBSTRING_INDEX(t.hos_goods_id, '-', -1) LIKE ? OR t.hos_goods_name LIKE ? OR t.goods_gg LIKE ?)")
		} else {
			filters = append(filters, "AND (t.hos_goods_id LIKE ? OR g.goods_name LIKE ? OR g.goods_gg LIKE ?)")
		}
		like := "%" + word + "%"
		args = append(args, like, like, like)
	}
	switch f.Mode {
	case "":
	case "16", "60":
		filters = append(filters, "AND t.pur_mode = ?")
		args = append(args, f.Mode)
	case "20":
		filters = append(filters, "AND t.pur_mode IN (20,25)")
	default:
		return "", nil, errors.New("采购模式无效")
	}
	if f.Supplier != "" {
		filters = append(filters, "AND t.prov_id = ?")
		args = append(args, f.Supplier)
	}
	if word := strings.TrimSpace(f.Manufacturer); word != "" {
		filters = append(filters, "AND g.hos_mfrs_name LIKE ?")
		args = append(args, "%"+word+"%")
	}
	switch f.Charging {
	case "":
	case "0", "1":
		if detail && f.Charging == "0" {
			filters = append(filters, "AND IF(g.charging = 1, 1, 0) = ?")
		} else {
			filters = append(filters, "AND g.charging = ?")
		}
		args = append(args, f.Charging)
	default:
		return "", nil, errors.New("是否收费条件无效")
	}
	switch f.Volume {
	case "":
	case "1":
		filters = append(filters, "AND t.normal_contract_id IS NOT NULL")
	case "0":
		filters = append(filters, "AND t.normal_contract_id IS NULL")
	default:
		return "", nil, errors.New("是否带量条件无效")
	}
	return strings.Join(filters, "\n    "), args, nil
}

type summaryRow struct {
	Dept            *string  `json:"dept"`
	GoodsID         *string  `json:"goods_id"`
	Name            *string  `json:"name"`
	Spec            *string  `json:"spec"`
	Unit            *string  `json:"unit"`
	Price           *float64 `json:"price"`
	Qty             *float64 `json:"qty"`
	Amount          float64  `json:"amount"`
	Mode            string   `json:"mode"`
	Charging        string   `json:"charging"`
	SecondKind      *string  `json:"second_kind"`
	ThirdKind       *string  `json:"third_kind"`
	Supplier        *string  `json:"supplier"`
	Certificate     *string  `json:"certificate"`
	ICDCode         *string  `json:"icd_code"`
	PlatformCode    *string  `json:"platform_code"`
	HISCode         *string  `json:"his_code"`
	Manufacturer    *string  `json:"manufacturer"`
	Kind18          string   `json:"kind18"`
	Kind18Content   *string  `json:"kind18_content"`
	Volume          string   `json:"volume"`
	FinanceClassify *string  `json:"finance_classify"`
}

func readConsumptionSummary(ctx context.Context, db *sql.DB, query string, args []any) ([]summaryRow, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []summaryRow{}
	for rows.Next() {
		var r summaryRow
		if err := rows.Scan(&r.Dept, &r.GoodsID, &r.Name, &r.Spec, &r.Unit, &r.Price, &r.Qty, &r.Amount,
			&r.Mode, &r.Charging, &r.SecondKind, &r.ThirdKind, &r.Supplier, &r.Certificate, &r.ICDCode,
			&r.PlatformCode, &r.HISCode, &r.Manufacturer, &r.Kind18, &r.Kind18Content, &r.Volume, &r.FinanceClassify); err != nil {
			return nil, err
		}
		result = append(result, r)
	}
	return result, rows.Err()
}

func (s *Server) consumptionSummary(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	fail := func(status int, message string) { respond(w, status, map[string]string{"message": message}) }
	var f summaryFilter
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&f) != nil {
		fail(400, "消耗查询条件无效")
		return
	}
	query, args, err := f.query()
	if err != nil {
		fail(400, err.Error())
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		fail(503, "耗材数据库不可用")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	rows, err := readConsumptionSummary(ctx, service.DB, query, args)
	if err != nil {
		log.Printf("消耗汇总查询失败 (%T)", err)
		fail(503, "消耗汇总查询失败，请检查数据库连接或缩小查询范围后重试")
		return
	}
	respond(w, 200, map[string]any{"rows": rows})
}
