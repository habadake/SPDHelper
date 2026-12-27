package deptimport

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"
)

const CorpID = "h00a2"

type Department struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Code     string `json:"code"`
	DeptKind string `json:"dept_kind"`
}
type Selection struct {
	SPDID      string `json:"spd_id"`
	SupplierID string `json:"supplier_id"`
}
type Good struct{ ID, SPDID, SupplierID, Name, PurMode string }
type Warehouse struct {
	ID, Name  string
	Exclusive bool
}
type Shelf struct {
	ID, WarehouseID, Code string
	Type                  int
}
type Layout struct {
	Warehouses []Warehouse
	Shelves    []Shelf
}
type Preparation struct {
	Goods             []Good
	Disabled, Missing int
	Target            Department
	HospitalName      string
}
type Source interface {
	Departments(context.Context) ([]Department, error)
	Prepare(context.Context, []Selection) (Preparation, error)
	Layout(context.Context, string) (Layout, error)
}
type SQLSource struct {
	DB           *sql.DB
	CenterDeptID string
}

func (s *SQLSource) Departments(ctx context.Context) ([]Department, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rows, e := s.DB.QueryContext(ctx, `SELECT id,COALESCE(NULLIF(ename,''),cname,''),COALESCE(code,''),COALESCE(dept_kind,'') FROM sys_org WHERE corp_id=? AND flag='1' AND NOT (remark <=> 'unused') ORDER BY COALESCE(ordinal,2147483647),id`, CorpID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	result := []Department{}
	for rows.Next() {
		var d Department
		if e = rows.Scan(&d.ID, &d.Name, &d.Code, &d.DeptKind); e != nil {
			return nil, e
		}
		result = append(result, d)
	}
	return result, rows.Err()
}
func (s *SQLSource) Prepare(ctx context.Context, selections []Selection) (Preparation, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	p := Preparation{Target: Department{ID: s.CenterDeptID, Name: "SPD运营中心"}}
	if p.Target.ID == "" {
		return p, fmt.Errorf("未配置 SPD运营中心科室 ID")
	}
	var e error
	if e = s.DB.QueryRowContext(ctx, `SELECT COALESCE(NULLIF(ename,''),cname,'') FROM sys_org WHERE id=?`, CorpID).Scan(&p.HospitalName); e != nil && !errors.Is(e, sql.ErrNoRows) {
		return p, e
	}
	seen := map[string]bool{}
	unique := []Selection{}
	for _, selection := range selections {
		if _, e = strconv.ParseUint(selection.SPDID, 10, 63); e != nil || len(selection.SupplierID) > 128 {
			return p, fmt.Errorf("产品 ID 或供应商 ID 无效")
		}
		for _, r := range selection.SPDID {
			if r < '0' || r > '9' {
				return p, fmt.Errorf("产品 ID 只能是数字")
			}
		}
		n, _ := strconv.ParseUint(selection.SPDID, 10, 63)
		selection.SPDID = strconv.FormatUint(n, 10)
		key := selection.SPDID + "|" + selection.SupplierID
		if !seen[key] {
			seen[key] = true
			unique = append(unique, selection)
		}
	}
	found := map[string]bool{}
	rawSeen := map[string]bool{}
	for start := 0; start < len(unique); start += 300 {
		end := start + 300
		if end > len(unique) {
			end = len(unique)
		}
		clause := []string{}
		args := []any{CorpID}
		for _, selection := range unique[start:end] {
			n, _ := strconv.ParseInt(selection.SPDID, 10, 64)
			clause = append(clause, "(CAST(SUBSTRING_INDEX(id,'-',-1) AS SIGNED)=? AND prov_id=?)")
			args = append(args, n, selection.SupplierID)
		}
		rows, e := s.DB.QueryContext(ctx, `SELECT id,CAST(SUBSTRING_INDEX(id,'-',-1) AS SIGNED),COALESCE(prov_id,''),COALESCE(goods_name,''),COALESCE(pur_mode,''),COALESCE(flag,'') FROM hos_goods_info WHERE hos_id=? AND (`+strings.Join(clause, " OR ")+`) ORDER BY id`, args...)
		if e != nil {
			return p, e
		}
		for rows.Next() {
			var good Good
			var flag string
			if e = rows.Scan(&good.ID, &good.SPDID, &good.SupplierID, &good.Name, &good.PurMode, &flag); e != nil {
				rows.Close()
				return p, e
			}
			found[good.SPDID+"|"+good.SupplierID] = true
			if rawSeen[good.ID] {
				continue
			}
			rawSeen[good.ID] = true
			if flag != "1" {
				p.Disabled++
				continue
			}
			p.Goods = append(p.Goods, good)
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return p, e
		}
	}
	for _, selection := range unique {
		if !found[selection.SPDID+"|"+selection.SupplierID] {
			p.Missing++
		}
	}
	sort.Slice(p.Goods, func(i, j int) bool { return p.Goods[i].ID < p.Goods[j].ID })
	return p, nil
}
func (s *SQLSource) Layout(ctx context.Context, deptID string) (Layout, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	result := Layout{}
	rows, e := s.DB.QueryContext(ctx, `SELECT id,COALESCE(stoc_name,''),COALESCE(is_exclusive,0) FROM stoc_info WHERE hos_id=? AND dept_id=? ORDER BY id`, CorpID, deptID)
	if e != nil {
		return result, e
	}
	for rows.Next() {
		var w Warehouse
		if e = rows.Scan(&w.ID, &w.Name, &w.Exclusive); e != nil {
			rows.Close()
			return result, e
		}
		result.Warehouses = append(result.Warehouses, w)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	rows, e = s.DB.QueryContext(ctx, `SELECT sh.id,sh.prov_id,sh.shelf_code,sh.shelf_type FROM stock_shelf sh INNER JOIN stoc_info st ON st.id=sh.prov_id WHERE st.hos_id=? AND st.dept_id=? AND sh.kind=20 AND sh.shelf_type IN ('1','3') AND sh.shelf_code IS NOT NULL AND sh.shelf_code<>'' ORDER BY st.id,COALESCE(sh.ordinal,2147483647),sh.id`, CorpID, deptID)
	if e != nil {
		return result, e
	}
	defer rows.Close()
	for rows.Next() {
		var shelf Shelf
		if e = rows.Scan(&shelf.ID, &shelf.WarehouseID, &shelf.Code, &shelf.Type); e != nil {
			return result, e
		}
		result.Shelves = append(result.Shelves, shelf)
	}
	return result, rows.Err()
}
