package server

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/xlsx"
)

//go:embed secondary_stock.sql
var secondaryStockSQL string

type secondaryStockRow struct {
	GoodsID        string      `json:"goods_id"`
	Name           string      `json:"name"`
	Spec           string      `json:"spec"`
	Maker          string      `json:"maker"`
	Department     string      `json:"department"`
	Qty            string      `json:"qty"`
	Batch          string      `json:"batch"`
	Supplier       string      `json:"supplier"`
	Price          json.Number `json:"price"`
	Amount         json.Number `json:"amount"`
	ProductionDate string      `json:"production_date"`
	Expiry         string      `json:"expiry"`
	InTime         string      `json:"in_time"`
	Temporary      string      `json:"temporary"`
	Volume         string      `json:"volume"`
	Certificate    string      `json:"certificate"`
	ICDCode        string      `json:"icd_code"`
	HISCode        string      `json:"his_code"`
	PlatformCode   string      `json:"platform_code"`
	UniqueCode     string      `json:"unique_code"`
	Mode           string      `json:"mode"`
	FinancialKind  string      `json:"financial_kind"`
}

var stockLikeEscapes = strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")

func secondaryStockQuery(corp string, filters url.Values) (string, []any, string) {
	mode, temporary := filters.Get("mode"), filters.Get("temporary")
	if mode != "" && mode != "10" && mode != "20" {
		return "", nil, "物资类型无效"
	}
	if temporary != "" && temporary != "yes" && temporary != "no" {
		return "", nil, "临采状态无效"
	}
	query := secondaryStockSQL
	args := []any{corp}
	for _, field := range []struct{ key, clause string }{
		{"dept_id", "w.dept_id = ?"},
		{"supplier_id", "COALESCE(NULLIF(s.prov_id, ''), g.prov_id) = ?"},
		{"mode", "g.pur_mode = ?"},
	} {
		if value := strings.TrimSpace(filters.Get(field.key)); value != "" {
			if utf8.RuneCountInString(value) > 500 {
				return "", nil, "筛选内容不能超过 500 个字符"
			}
			query += " AND " + field.clause
			args = append(args, value)
		}
	}
	if value := strings.TrimSpace(filters.Get("unique_code")); value != "" {
		if utf8.RuneCountInString(value) > 500 {
			return "", nil, "筛选内容不能超过 500 个字符"
		}
		query += " AND g.pur_mode = 20 AND (s.unique_code = ? OR code.wym_code = ?)"
		args = append(args, value, value)
	}
	if temporary == "yes" {
		query += " AND g.temp_purchase = '1'"
	}
	if temporary == "no" {
		query += " AND COALESCE(g.temp_purchase, '0') <> '1'"
	}
	for _, field := range []struct {
		key, clause string
		count       int
	}{
		{"keyword", "(SUBSTRING_INDEX(s.hos_goods_id, '-', -1) LIKE ? ESCAPE '!' OR COALESCE(NULLIF(b.hos_goods_name, ''), g.goods_name) LIKE ? ESCAPE '!' OR g.goods_gg LIKE ? ESCAPE '!')", 3},
		{"maker", "g.hos_mfrs_name LIKE ? ESCAPE '!'", 1},
		{"certificate", "b.certificate_code LIKE ? ESCAPE '!'", 1},
	} {
		if value := strings.TrimSpace(filters.Get(field.key)); value != "" {
			if utf8.RuneCountInString(value) > 500 {
				return "", nil, "筛选内容不能超过 500 个字符"
			}
			query += " AND " + field.clause
			pattern := "%" + stockLikeEscapes.Replace(value) + "%"
			for range field.count {
				args = append(args, pattern)
			}
		}
	}
	return query + " ORDER BY s.hos_goods_id, s.id", args, ""
}

func readSecondaryStock(ctx context.Context, db stockQuerier, query string, args []any) ([]secondaryStockRow, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []secondaryStockRow{}
	for rows.Next() {
		var item secondaryStockRow
		if err := rows.Scan(&item.GoodsID, &item.Name, &item.Spec, &item.Maker, &item.Department, &item.Qty, &item.Batch,
			&item.Supplier, &item.Price, &item.Amount, &item.ProductionDate, &item.Expiry, &item.InTime, &item.Temporary,
			&item.Volume, &item.Certificate, &item.ICDCode, &item.HISCode, &item.PlatformCode, &item.UniqueCode,
			&item.Mode, &item.FinancialKind); err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Server) secondaryStockScope(w http.ResponseWriter, r *http.Request) (*materials.Service, string) {
	login := s.validatedSession(w, r)
	if login == nil {
		return nil, ""
	}
	var profile struct {
		Data departmentCorp `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.ID == "" {
		respond(w, 403, map[string]string{"message": "无法确认当前登录机构"})
		return nil, ""
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, 503, map[string]string{"message": "二级库存数据库不可用"})
		return nil, ""
	}
	return service, profile.Data.ID
}

func (s *Server) secondaryStock(w http.ResponseWriter, r *http.Request) {
	s.serveSecondaryStock(w, r, false)
}

func (s *Server) secondaryStockInventory(w http.ResponseWriter, r *http.Request) {
	s.serveSecondaryStock(w, r, true)
}

func (s *Server) serveSecondaryStock(w http.ResponseWriter, r *http.Request, inventory bool) {
	service, corp := s.secondaryStockScope(w, r)
	if service == nil {
		return
	}
	query, args, message := secondaryStockQuery(corp, r.URL.Query())
	if message != "" {
		respond(w, 400, map[string]string{"message": message})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	rows, err := readSecondaryStock(ctx, service.DB, query, args)
	if err != nil {
		log.Printf("二级库存查询失败 (%T)", err)
		respond(w, 503, map[string]string{"message": "二级库存查询失败，请重试"})
		return
	}
	if inventory {
		inventoryRows, err := secondaryStockInventoryRows(rows)
		if err != nil {
			log.Printf("二级库存盘点表汇总失败: %v", err)
			respond(w, 500, map[string]string{"message": "库存数量格式异常，无法生成盘点表"})
			return
		}
		s.sendWorkbook(w, "二级库存盘点表", func(out io.Writer) error {
			return xlsx.WriteInventory(out, inventoryRows, time.Now())
		})
		return
	}
	respond(w, 200, map[string]any{"rows": rows})
}

func secondaryStockInventoryRows(stock []secondaryStockRow) ([][]string, error) {
	type item struct {
		row       []string
		quantity  big.Rat
		suppliers map[string]struct{}
	}
	byID := make(map[string]*item)
	for index, row := range stock {
		entry := byID[row.GoodsID]
		if entry == nil {
			entry = &item{
				row:       []string{row.GoodsID, row.Name, row.Spec, row.Maker, "", "", ""},
				suppliers: make(map[string]struct{}),
			}
			byID[row.GoodsID] = entry
		}
		if row.Supplier != "" {
			entry.suppliers[row.Supplier] = struct{}{}
		}
		var qty big.Rat
		if _, ok := qty.SetString(row.Qty); !ok {
			return nil, fmt.Errorf("invalid quantity in stock row %d", index+1)
		}
		entry.quantity.Add(&entry.quantity, &qty)
	}
	rows := make([][]string, 0, len(byID))
	for _, entry := range byID {
		places, _ := entry.quantity.FloatPrec()
		entry.row[4] = strings.Join(slices.Sorted(maps.Keys(entry.suppliers)), "、")
		entry.row[5] = entry.quantity.FloatString(places)
		rows = append(rows, entry.row)
	}
	slices.SortFunc(rows, func(a, b []string) int {
		return cmp.Or(cmp.Compare(a[4], b[4]), cmp.Compare(a[0], b[0]))
	})
	return rows, nil
}

type secondaryStockOption struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func readSecondaryStockOptions(ctx context.Context, db stockQuerier, query, corp string) ([]secondaryStockOption, error) {
	rows, err := db.QueryContext(ctx, query, corp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	options := []secondaryStockOption{}
	for rows.Next() {
		var item secondaryStockOption
		if err := rows.Scan(&item.ID, &item.Name); err != nil {
			return nil, err
		}
		options = append(options, item)
	}
	return options, rows.Err()
}

func (s *Server) secondaryStockOptions(w http.ResponseWriter, r *http.Request) {
	service, corp := s.secondaryStockScope(w, r)
	if service == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	departments, err := readSecondaryStockOptions(ctx, service.DB, `SELECT d.id, COALESCE(NULLIF(d.ename, ''), NULLIF(d.cname, ''), d.id)
FROM sys_org d WHERE d.corp_id = ? AND EXISTS (
    SELECT 1 FROM stoc_info w WHERE w.hos_id = d.corp_id AND w.dept_id = d.id
) ORDER BY d.ename, d.id`, corp)
	if err != nil {
		log.Printf("二级库存科室读取失败 (%T)", err)
		respond(w, 503, map[string]string{"message": "科室列表读取失败，请重试"})
		return
	}
	suppliers, err := readSecondaryStockOptions(ctx, service.DB, `SELECT DISTINCT c.id, COALESCE(NULLIF(c.cname, ''), c.id)
FROM hos_stockpile s
JOIN stoc_info w ON w.id = s.stoc_id AND w.hos_id = s.hos_id
JOIN hos_goods_info g ON g.id = s.hos_goods_id AND g.hos_id = s.hos_id
JOIN bas_company_info c ON c.id = COALESCE(NULLIF(s.prov_id, ''), g.prov_id)
WHERE s.hos_id = ? AND s.qty > 0 ORDER BY 2, 1`, corp)
	if err != nil {
		log.Printf("二级库存供应商读取失败 (%T)", err)
		respond(w, 503, map[string]string{"message": "供应商列表读取失败，请重试"})
		return
	}
	defaultDept := ""
	for _, dept := range departments {
		if dept.ID == s.Config.SPD.CenterDeptID {
			defaultDept = dept.ID
			break
		}
		if dept.Name == "SPD运营中心" {
			defaultDept = dept.ID
		}
	}
	respond(w, 200, map[string]any{"departments": departments, "suppliers": suppliers, "default_dept_id": defaultDept})
}
