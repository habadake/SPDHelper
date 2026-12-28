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
type DepartmentGood struct {
	Flag, TargetID string
}
type ShelfBinding struct {
	GoodsID, ShelfID string
}
type DepartmentMaintenance struct {
	Goods         map[string]DepartmentGood
	Shelved       map[string]bool
	Occupied      map[string]bool
	DuplicateGood string
}
type Source interface {
	Departments(context.Context) ([]Department, error)
	Prepare(context.Context, []Selection) (Preparation, error)
	Recheck(context.Context, []Good) ([]Good, error)
	Maintenance(context.Context, []string, []Good) (map[string]DepartmentMaintenance, error)
	DepartmentGoods(context.Context, string, []Good) (map[string]DepartmentGood, error)
	ShelfBindings(context.Context, string, []Good) ([]ShelfBinding, error)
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

func (s *SQLSource) Recheck(ctx context.Context, goods []Good) ([]Good, error) {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Preparation already resolved the full hospital product IDs. Recheck by
	// ID so every department can avoid running the numeric suffix search.
	active := make(map[string]Good, len(goods))
	for start := 0; start < len(goods); start += 1000 {
		batch := goods[start:min(start+1000, len(goods))]
		args := make([]any, 1, len(batch)+1)
		args[0] = CorpID
		for _, good := range batch {
			args = append(args, good.ID)
		}
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(batch)), ",")
		rows, err := s.DB.QueryContext(ctx, `SELECT id,COALESCE(prov_id,''),COALESCE(pur_mode,'') FROM hos_goods_info WHERE hos_id=? AND flag='1' AND id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var current Good
			if err = rows.Scan(&current.ID, &current.SupplierID, &current.PurMode); err != nil {
				rows.Close()
				return nil, err
			}
			active[current.ID] = current
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	rechecked := make([]Good, 0, len(active))
	for _, good := range goods {
		if current, ok := active[good.ID]; ok && good.SupplierID == current.SupplierID {
			good.PurMode = current.PurMode
			rechecked = append(rechecked, good)
		}
	}
	return rechecked, nil
}

func (s *SQLSource) Maintenance(ctx context.Context, deptIDs []string, goods []Good) (map[string]DepartmentMaintenance, error) {
	result := map[string]DepartmentMaintenance{}
	if len(deptIDs) == 0 || len(goods) == 0 {
		return result, nil
	}
	filter := maintenanceFilter(deptIDs, goods)
	err := s.visitDepartmentGoods(ctx, filter, func(deptID, goodsID string, good DepartmentGood) {
		state := result[deptID]
		if state.Goods == nil {
			state.Goods = map[string]DepartmentGood{}
		}
		if _, exists := state.Goods[goodsID]; exists {
			state.DuplicateGood = goodsID
		}
		state.Goods[goodsID] = good
		result[deptID] = state
	})
	if err != nil {
		return nil, err
	}
	selected := make(map[string]bool, len(goods))
	for _, good := range goods {
		selected[good.ID] = true
	}
	// Exclusive shelves also need occupancy checks for products outside the selection.
	err = s.visitShelfBindings(ctx, filter, true, func(deptID string, binding ShelfBinding) {
		state := result[deptID]
		if state.Occupied == nil {
			state.Occupied = map[string]bool{}
		}
		state.Occupied[binding.ShelfID] = true
		if selected[binding.GoodsID] {
			if state.Shelved == nil {
				state.Shelved = map[string]bool{}
			}
			state.Shelved[binding.GoodsID] = true
		}
		result[deptID] = state
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

func (s *SQLSource) DepartmentGoods(ctx context.Context, deptID string, goods []Good) (map[string]DepartmentGood, error) {
	result := make(map[string]DepartmentGood, len(goods))
	if len(goods) == 0 {
		return result, nil
	}
	filter := maintenanceFilter([]string{deptID}, goods)
	var duplicate string
	err := s.visitDepartmentGoods(ctx, filter, func(_, goodsID string, good DepartmentGood) {
		if _, exists := result[goodsID]; exists {
			duplicate = goodsID
		}
		result[goodsID] = good
	})
	if err != nil {
		return nil, err
	}
	if duplicate != "" {
		return nil, fmt.Errorf("科室存在重复产品记录 %s，请先核对", duplicate)
	}
	return result, nil
}

type maintenanceScope struct {
	deptParams, goodsParams string
	args                    []any
}

// Keep the department and product scopes parameterized. The task caps both
// selections at a combined size below MySQL's prepared parameter limit.
func maintenanceFilter(deptIDs []string, goods []Good) maintenanceScope {
	args := make([]any, 1, len(deptIDs)+len(goods)+1)
	args[0] = CorpID
	for _, id := range deptIDs {
		args = append(args, id)
	}
	for _, good := range goods {
		args = append(args, good.ID)
	}
	deptParams := strings.TrimSuffix(strings.Repeat("?,", len(deptIDs)), ",")
	goodsParams := strings.TrimSuffix(strings.Repeat("?,", len(goods)), ",")
	return maintenanceScope{deptParams: deptParams, goodsParams: goodsParams, args: args}
}

func (s *SQLSource) visitDepartmentGoods(ctx context.Context, scope maintenanceScope, visit func(string, string, DepartmentGood)) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	rows, err := s.DB.QueryContext(ctx, `SELECT dept_id,goods_id,COALESCE(flag,''),COALESCE(target_dept_id,'')
FROM dept_goods_info WHERE hos_id=? AND dept_id IN (`+scope.deptParams+`) AND goods_id IN (`+scope.goodsParams+`)`, scope.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var deptID, goodsID string
		var good DepartmentGood
		if err := rows.Scan(&deptID, &goodsID, &good.Flag, &good.TargetID); err != nil {
			return err
		}
		visit(deptID, goodsID, good)
	}
	return rows.Err()
}

func (s *SQLSource) ShelfBindings(ctx context.Context, deptID string, goods []Good) ([]ShelfBinding, error) {
	if len(goods) == 0 {
		return nil, nil
	}
	filter := maintenanceFilter([]string{deptID}, goods)
	var result []ShelfBinding
	err := s.visitShelfBindings(ctx, filter, false, func(_ string, binding ShelfBinding) {
		result = append(result, binding)
	})
	return result, err
}

func (s *SQLSource) visitShelfBindings(ctx context.Context, scope maintenanceScope, includeExclusive bool, visit func(string, ShelfBinding)) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	exclusiveFilter := ""
	if includeExclusive {
		exclusiveFilter = " OR st.is_exclusive=1"
	}
	// Shelf codes are scoped to a warehouse and goods_id identifies a hospital product.
	rows, err := s.DB.QueryContext(ctx, `SELECT st.dept_id,b.goods_id,sh.id
FROM stoc_info st
JOIN stoc_shelf_goods_info b ON b.stoc_id=st.id AND b.hos_id=st.hos_id
JOIN stock_shelf sh ON sh.prov_id=st.id AND sh.shelf_code=b.shelf_code AND sh.kind=20
WHERE st.hos_id=? AND st.dept_id IN (`+scope.deptParams+`)
  AND b.goods_id IS NOT NULL AND b.shelf_code<>'' AND (b.goods_id IN (`+scope.goodsParams+`)`+exclusiveFilter+`)`, scope.args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var deptID string
		var binding ShelfBinding
		if err := rows.Scan(&deptID, &binding.GoodsID, &binding.ShelfID); err != nil {
			return err
		}
		visit(deptID, binding)
	}
	return rows.Err()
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
