package deptimport

import (
	"context"
	"errors"
	"fmt"
	"time"

	"nimaime/spdhelper/internal/spd"
)

const PackageSetPath = "/unitPackageService/baseData/batchPkgSet"

type PackageOptions struct {
	Size          string `json:"size"`
	AllowNonStock bool   `json:"allow_non_stock"`
	ConsumeMode   int    `json:"consume_mode"`
	Overwrite     bool   `json:"overwrite"`
}

func (o PackageOptions) Validate() error {
	if o.Size != "min" && o.Size != "max" {
		return fmt.Errorf("请选择最小包或最大包")
	}
	if o.ConsumeMode != 10 && o.ConsumeMode != 20 {
		return fmt.Errorf("请选择自动消耗或手动消耗")
	}
	return nil
}

type PackageDefinition struct {
	ID, BranchGoodsID string
	Flag              int
}
type PackageSource interface {
	PackageDefinitions(context.Context, string) ([]PackageDefinition, error)
	PackageDepartments(ctx context.Context, goodsID string, deptIDs []string, center string, overwrite bool) ([]string, error)
}

// Definitions arrive in exact decimal QTY order from MySQL. Preserve that order when selecting.
func choosePackage(definitions []PackageDefinition, o PackageOptions) (PackageDefinition, bool) {
	available := []PackageDefinition{}
	regular := 0
	for _, d := range definitions {
		if d.Flag == 1 || d.Flag == 2 {
			available = append(available, d)
			if d.Flag == 1 {
				regular++
			}
		}
	}
	if len(available) == 1 {
		return available[0], true
	}
	candidates := []PackageDefinition{}
	for _, d := range available {
		if d.Flag == 1 || (regular < 2 && o.AllowNonStock) {
			candidates = append(candidates, d)
		}
	}
	if len(candidates) == 0 {
		return PackageDefinition{}, false
	}
	if o.Size == "max" {
		return candidates[len(candidates)-1], true
	}
	return candidates[0], true
}
func (s *SQLSource) PackageDefinitions(ctx context.Context, goodsID string) ([]PackageDefinition, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	rows, e := s.DB.QueryContext(ctx, `SELECT ID, BRANCH_GOODS_ID, EFF_FLAG FROM branch_goods_pkg_def WHERE HOS_GOODS_ID=? AND HOS_ID=? AND EFF_FLAG IN ('1','2') AND QTY>0 AND BRANCH_GOODS_ID IS NOT NULL AND BRANCH_GOODS_ID<>'' ORDER BY QTY, ID`, goodsID, CorpID)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []PackageDefinition
	for rows.Next() {
		var d PackageDefinition
		if e = rows.Scan(&d.ID, &d.BranchGoodsID, &d.Flag); e != nil {
			return nil, e
		}
		result = append(result, d)
	}
	return result, rows.Err()
}
func (s *SQLSource) PackageDepartments(ctx context.Context, goodsID string, deptIDs []string, center string, overwrite bool) ([]string, error) {
	if len(deptIDs) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	scope := maintenanceFilter(deptIDs, []Good{{ID: goodsID}})
	query := `SELECT DISTINCT d.dept_id FROM dept_goods_info d JOIN hos_goods_info h ON h.id=d.goods_id
WHERE d.hos_id=? AND d.dept_id IN (` + scope.deptParams + `) AND d.goods_id IN (` + scope.goodsParams + `)
  AND d.flag='1' AND h.flag='1' AND h.pur_mode='10' AND d.dept_id<>?`
	if !overwrite {
		query += " AND d.pkg_def_id IS NULL"
	}
	query += " ORDER BY d.dept_id"
	rows, e := s.DB.QueryContext(ctx, query, append(scope.args, center)...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			return nil, e
		}
		result = append(result, id)
	}
	return result, rows.Err()
}

type PackageResult struct {
	SPDID       string `json:"spd_id"`
	Name        string `json:"name"`
	Status      string `json:"status"`
	Message     string `json:"message"`
	Departments int    `json:"departments"`
	AuthFailed  bool   `json:"-"`
}

func configurePackage(ctx context.Context, source PackageSource, api API, good Good, deptIDs []string, center string, options PackageOptions) PackageResult {
	result := PackageResult{SPDID: good.SPDID, Name: good.Name, Status: "failed"}
	defs, e := source.PackageDefinitions(ctx, good.ID)
	if e != nil {
		result.Message = "读取院区单元包失败"
		return result
	}
	definition, ok := choosePackage(defs, options)
	if !ok {
		result.Status = "skipped"
		result.Message = "请先设置院区单元包"
		return result
	}
	departments, e := source.PackageDepartments(ctx, good.ID, deptIDs, center, options.Overwrite)
	if e != nil {
		result.Message = "读取科室产品失败"
		return result
	}
	if len(departments) == 0 {
		result.Status = "skipped"
		result.Message = "没有符合条件的科室产品"
		return result
	}
	_, e = call(ctx, api, PackageSetPath, Record{"deptIds": departments, "consumeMode": options.ConsumeMode, "pkgQtyDef": definition.ID, "branchGoodsId": definition.BranchGoodsID})
	if e != nil {
		result.Message = e.Error() + "，请核对原站结果"
		result.AuthFailed = errors.Is(e, spd.ErrAuth)
		return result
	}
	result.Status = "success"
	result.Departments = len(departments)
	result.Message = "单元包设置成功"
	return result
}
