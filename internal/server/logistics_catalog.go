package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

type logisticsKind struct {
	ID     string `json:"id"`
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

type catalogRow struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Spec       string   `json:"spec"`
	Unit       string   `json:"unit"`
	Created    string   `json:"created"`
	Flag       string   `json:"flag"`
	LinkID     string   `json:"link_id"`
	SupplierID string   `json:"supplier_id"`
	Supplier   string   `json:"supplier"`
	IsDefault  string   `json:"is_default"`
	Price      string   `json:"price"`
	Kinds      []string `json:"kinds"`
}

type catalogData struct {
	Kinds []logisticsKind `json:"kinds"`
	Rows  []catalogRow    `json:"rows"`
}

// Group only category mappings. Each supplier link must retain its own ID and
// price, and goods without a link must still appear in the catalog.
const catalogSQL = `SELECT g.id, COALESCE(g.goods_name,''), COALESCE(g.goods_gg,''), COALESCE(g.unit,''),
 COALESCE(DATE_FORMAT(g.fill_date,'%Y-%m-%d %T'),''), g.flag,
 COALESCE(p.id,''), COALESCE(p.prov_id,''), COALESCE(NULLIF(b.cname,''),p.prov_id,''),
 COALESCE(p.is_default,''), p.price, COALESCE(k.kind_ids,'')
FROM lmm_goods_info g
LEFT JOIN (SELECT id, goods_id, prov_id, is_default, price FROM lmm_prov_goods
           WHERE hos_id = ? LIMIT 18446744073709551615) p ON p.goods_id = g.id
LEFT JOIN bas_company_info b ON b.id = p.prov_id
LEFT JOIN (SELECT goods_id, GROUP_CONCAT(DISTINCT kind_code_id ORDER BY kind_code_id) AS kind_ids
           FROM lmm_kind_goods WHERE hos_id = ? GROUP BY goods_id) k ON k.goods_id = g.id
WHERE g.hos_id = ?
ORDER BY g.fill_date DESC, g.id DESC, p.is_default DESC, b.cname, p.id`

func readLogisticsKinds(ctx context.Context, db *sql.DB, hosID string) ([]logisticsKind, error) {
	result := []logisticsKind{}
	kinds, err := db.QueryContext(ctx, `SELECT id, COALESCE(p_id,''), COALESCE(cname,'')
FROM lmm_kind_code WHERE hos_id = ? ORDER BY in_code, id`, hosID)
	if err != nil {
		return nil, err
	}
	defer kinds.Close()
	for kinds.Next() {
		var k logisticsKind
		if err := kinds.Scan(&k.ID, &k.Parent, &k.Name); err != nil {
			return nil, err
		}
		result = append(result, k)
	}
	return result, kinds.Err()
}

func readCatalog(ctx context.Context, db *sql.DB, hosID string) (catalogData, error) {
	kinds, err := readLogisticsKinds(ctx, db, hosID)
	data := catalogData{Kinds: kinds, Rows: []catalogRow{}}
	if err != nil {
		return data, err
	}

	rows, err := db.QueryContext(ctx, catalogSQL, hosID, hosID, hosID)
	if err != nil {
		return data, err
	}
	defer rows.Close()
	for rows.Next() {
		var row catalogRow
		var price sql.NullString
		var ids string
		if err := rows.Scan(&row.ID, &row.Name, &row.Spec, &row.Unit, &row.Created, &row.Flag, &row.LinkID,
			&row.SupplierID, &row.Supplier, &row.IsDefault, &price, &ids); err != nil {
			return data, err
		}
		row.Price = price.String
		row.Kinds = []string{}
		if ids != "" {
			row.Kinds = strings.Split(ids, ",")
		}
		data.Rows = append(data.Rows, row)
	}
	return data, rows.Err()
}

const catalogInsertPath = "/api/logistics/catalog/items/new"

func (s *Server) logisticsCatalog(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	var profile struct {
		Data struct {
			CorpID string `json:"corpId"`
		} `json:"data"`
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.CorpID == "" {
		respond(w, 403, map[string]string{"message": "未获取到登录机构，请重新登录"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, 503, map[string]string{"message": "后勤数据库不可用"})
		return
	}
	if id := r.PathValue("id"); id != "" || r.URL.Path == catalogInsertPath {
		defer func() { _ = s.Store.Update(cookie.Value, login) }()
		s.editCatalog(w, r, login, service, profile.Data.CorpID, id)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	if r.Method == http.MethodPost {
		s.catalogAction(ctx, w, r, login, service.DB, profile.Data.CorpID)
		return
	}
	data, err := readCatalog(ctx, service.DB, profile.Data.CorpID)
	if err != nil {
		log.Printf("后勤物资目录查询失败 (%T)", err)
		respond(w, 503, map[string]string{"message": "后勤物资目录读取失败，请刷新重试"})
		return
	}
	respond(w, 200, data)
}

type catalogAction struct {
	Action     string `json:"action"`
	ID         string `json:"id"`
	LinkID     string `json:"link_id"`
	SupplierID string `json:"supplier_id"`
}

func (s *Server) catalogAction(ctx context.Context, w http.ResponseWriter, r *http.Request, login *spd.Session, db *sql.DB, hosID string) {
	var input catalogAction
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&input) != nil || input.ID == "" {
		respond(w, 400, map[string]string{"message": "物资操作参数无效"})
		return
	}
	var path, id string
	var payload any
	var err error
	switch input.Action {
	case "enable", "disable":
		flag := 0
		if input.Action == "enable" {
			flag = 1
		}
		err = db.QueryRowContext(ctx, `SELECT id FROM lmm_goods_info WHERE hos_id=? AND id=? AND flag=?`,
			hosID, input.ID, strconv.Itoa(1-flag)).Scan(&id)
		path = "/lmmService/lmmGoodsInfo/updateGoodsInfoFlag"
		payload = map[string]any{"ids": []string{id}, "flag": flag}
	case "remove":
		if input.LinkID == "" || input.SupplierID == "" {
			respond(w, 400, map[string]string{"message": "缺少供应商关联信息"})
			return
		}
		err = db.QueryRowContext(ctx, `SELECT id FROM lmm_prov_goods WHERE hos_id=? AND id=? AND goods_id=? AND prov_id=?`,
			hosID, input.LinkID, input.ID, input.SupplierID).Scan(&id)
		path = "/lmmService/lmmProvGoods/deleteById/" + url.PathEscape(id)
	default:
		respond(w, 400, map[string]string{"message": "不支持的物资操作"})
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		respond(w, 409, map[string]string{"message": "物资状态或供应商关联已变化，请刷新后重试"})
		return
	}
	if err != nil {
		respond(w, 503, map[string]string{"message": "无法核对后勤物资，请刷新后重试"})
		return
	}
	result, err := s.SPD.DoJSON(r.Context(), login, http.MethodPost, path, payload)
	cookie, _ := r.Cookie(cookieName)
	_ = s.Store.Update(cookie.Value, login)
	catalogWriteResult(w, result, err)
}

func catalogWriteResult(w http.ResponseWriter, result map[string]json.RawMessage, err error) {
	if err != nil {
		respond(w, 502, map[string]string{"message": "未能确认操作结果，请刷新列表核对后再操作"})
		return
	}
	if strings.Trim(string(result["code"]), `"`) != "0" {
		var msg string
		_ = json.Unmarshal(result["msg"], &msg)
		if msg == "" {
			msg = "原站未确认操作成功"
		}
		respond(w, 502, map[string]string{"message": msg})
		return
	}
	respond(w, 200, map[string]bool{"success": true})
}
