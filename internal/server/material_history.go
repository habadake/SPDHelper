package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

func (s *Server) materialHistory(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	id, err := strconv.ParseUint(r.URL.Query().Get("spd_id"), 10, 63)
	supplier := r.URL.Query().Get("supplier_id")
	if err != nil || supplier == "" || len(supplier) > 128 {
		respond(w, 400, map[string]string{"message": "物资或供应商 ID 无效"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok {
		s.materialError(w, errors.New("数据库未初始化"))
		return
	}
	var goodsID string
	err = service.DB.QueryRowContext(r.Context(), `SELECT id FROM hos_goods_info WHERE hos_id='h00a2' AND CAST(SUBSTRING_INDEX(id,'-',-1) AS SIGNED)=? AND prov_id=?`, id, supplier).Scan(&goodsID)
	if errors.Is(err, sql.ErrNoRows) {
		respond(w, 404, map[string]string{"message": "未找到该耗材"})
		return
	}
	if err != nil {
		s.materialError(w, err)
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		s.upstreamError(w, spd.ErrAuth)
		return
	}
	records := []json.RawMessage{}
	for page := 1; ; page++ {
		obj, err := s.SPD.DoJSON(r.Context(), login, "POST", "/spdHERPService/myGoods/hosGoods/getHnrmGoodsLog", map[string]any{"page": page, "rows": 100, "queryObject": map[string]any{"goodsId": goodsID, "queryType": 1}})
		if err != nil {
			if errors.Is(err, spd.ErrAuth) {
				s.Store.Delete(cookie.Value)
				s.clearCookie(w)
			}
			s.upstreamError(w, err)
			return
		}
		var result struct {
			Data  []json.RawMessage `json:"data"`
			Total int               `json:"total"`
		}
		if (string(obj["code"]) != "0" && string(obj["code"]) != `"0"`) || json.Unmarshal(obj["data"], &result) != nil || result.Total < 0 {
			respond(w, 502, map[string]string{"message": "变更记录查询失败"})
			return
		}
		records = append(records, result.Data...)
		if len(records) >= result.Total {
			break
		}
		if len(result.Data) == 0 {
			respond(w, 502, map[string]string{"message": "变更记录分页返回不完整，请重试"})
			return
		}
	}
	if err = s.Store.Update(cookie.Value, login); err != nil {
		s.upstreamError(w, spd.ErrAuth)
		return
	}
	respond(w, 200, map[string]any{"records": records})
}
