package server

import (
	"context"
	_ "embed"
	"encoding/json"
	"log"
	"net/http"
	"strings"

	"nimaime/spdhelper/internal/materials"
)

//go:embed level_stock.sql
var levelStockSQL string

type levelStockRow struct {
	DeptID     string `json:"dept_id"`
	Department string `json:"department"`
	GoodsID    string `json:"goods_id"`
	HIS        string `json:"his"`
	Name       string `json:"name"`
	Spec       string `json:"spec"`
	Maker      string `json:"maker"`
	Supplier   string `json:"supplier"`
	Charging   string `json:"charging"`
	Qty        string `json:"qty"`
}

func readLevelStock(ctx context.Context, db stockQuerier, corp string) ([]levelStockRow, error) {
	rows, err := db.QueryContext(ctx, levelStockSQL, corp)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []levelStockRow{}
	for rows.Next() {
		var item levelStockRow
		var erp string
		if err := rows.Scan(&item.DeptID, &item.Department, &erp, &item.GoodsID, &item.HIS,
			&item.Name, &item.Spec, &item.Maker, &item.Supplier, &item.Charging, &item.Qty); err != nil {
			return nil, err
		}
		if erp != "" {
			item.Department += "（" + erp + "）"
		}
		item.GoodsID = item.GoodsID[strings.LastIndexByte(item.GoodsID, '-')+1:]
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *Server) levelStock(w http.ResponseWriter, r *http.Request) {
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	var profile struct {
		Data departmentCorp `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.ID == "" {
		respond(w, 403, map[string]string{"message": "无法确认当前登录机构"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, 503, map[string]string{"message": "三级库数据库不可用"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	rows, err := readLevelStock(ctx, service.DB, profile.Data.ID)
	if err != nil {
		log.Printf("三级库库存查询失败 (%T)", err)
		respond(w, 503, map[string]string{"message": "三级库库存查询失败，请刷新重试"})
		return
	}
	respond(w, 200, map[string]any{"rows": rows})
}
