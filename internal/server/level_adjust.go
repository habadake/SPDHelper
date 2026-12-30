package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"nimaime/spdhelper/internal/materials"
)

const levelAdjustPath = "/spdHERPService/stockMgr/level/"

type levelAdjustment struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Qty     string `json:"qty"`
	Actual  string `json:"actual"`
	Remark  string `json:"remark"`
}

type levelAdjustRequest struct {
	Dept      string            `json:"dept"`
	Keyword   string            `json:"keyword"`
	Zero      string            `json:"zero"`
	Charging  string            `json:"charging"`
	GoodsID   string            `json:"goodsId"`
	Amount    string            `json:"amount"`
	Confirmed *deductionPlan    `json:"confirmed"`
	Changes   []levelAdjustment `json:"changes"`
}

type levelAdjustPage struct {
	Rows []map[string]json.RawMessage `json:"data"`
}

// The stock column is DECIMAL(18,2). Keep exact decimals through validation and forwarding.
var actualQtyPattern = regexp.MustCompile(`^(0|[1-9][0-9]{0,15})(\.[0-9]{1,2})?$`)

// Build the original SPD payload from freshly read stock records.
func (p levelAdjustPage) adjustedRows(changes []levelAdjustment, limited bool) ([]map[string]json.RawMessage, error) {
	byID := make(map[string]map[string]json.RawMessage, len(p.Rows))
	for _, row := range p.Rows {
		id := epcText(row, "id")
		if id == "" || byID[id] != nil {
			return nil, errors.New("三级库单号无效或重复")
		}
		byID[id] = row
	}
	result := make([]map[string]json.RawMessage, 0, len(changes))
	for _, change := range changes {
		row := byID[change.ID]
		if row == nil || change.Version == "" || epcText(row, "version") != change.Version || epcText(row, "qty") != change.Qty {
			return nil, errors.New("所选记录或库存已变化，请重新查询核对")
		}
		delete(byID, change.ID)
		if !actualQtyPattern.MatchString(change.Actual) {
			return nil, errors.New("实际库存数须为非负数，最多保留两位小数")
		}
		actual, _ := new(big.Rat).SetString(change.Actual)
		qty, ok := new(big.Rat).SetString(change.Qty)
		if !ok || limited && actual.Cmp(qty) > 0 {
			return nil, errors.New("实际库存数超出原站允许范围")
		}
		row["newQty"] = json.RawMessage(change.Actual)
		row["remark"], _ = json.Marshal(change.Remark)
		result = append(result, row)
	}
	return result, nil
}

func (s *Server) levelAdjust(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	login := s.validatedSession(w, r)
	if login == nil {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	defer s.Store.Update(cookie.Value, login)
	fail := func(status int, msg string) { respond(w, status, map[string]string{"message": msg}) }
	var profile struct {
		Data struct{ UserID, CorpID, OrgID, OrgName string }
	}
	if json.Unmarshal(login.LoginResult, &profile) != nil || profile.Data.UserID == "" || profile.Data.CorpID == "" || profile.Data.OrgID == "" {
		fail(403, "无法确认登录机构和科室")
		return
	}
	user := profile.Data
	action := strings.TrimPrefix(r.URL.Path, "/api/level-adjust/")
	save := action == "save"
	auto := action == "preview" || action == "deduct"
	var q levelAdjustRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || decoder.Decode(&q) != nil || decoder.Decode(new(any)) != io.EOF ||
		save != (len(q.Changes) > 0) || (action == "deduct") != (q.Confirmed != nil) ||
		(q.Zero != "" && q.Zero != "0" && q.Zero != "1") ||
		(q.Charging != "" && q.Charging != "0" && q.Charging != "1") ||
		(!auto && (q.GoodsID != "" || q.Amount != "")) {
		fail(400, "请检查查询条件和勾选的平账记录")
		return
	}
	if q.Dept == "" {
		q.Dept = user.OrgID
	}
	if auto {
		if q.GoodsID == "" || !strings.HasPrefix(q.Amount, "-") || !actualQtyPattern.MatchString(q.Amount[1:]) || strings.Trim(q.Amount[1:], "0.") == "" {
			fail(400, "请输入负数，例如 -20，最多两位小数")
			return
		}
	}
	ctx := r.Context()
	allowed, err := s.hasOriginalMenu(ctx, login, user.UserID, "views/storeMgr/stockpile/deptStockPileLevelList")
	if err != nil {
		fail(502, err.Error())
		return
	}
	if !allowed {
		fail(403, "当前账号没有原站三级库平账权限")
		return
	}
	configs, err := branchConfigs(ctx, s.SPD, login, url.PathEscape(user.CorpID))
	if err != nil {
		fail(502, "无法读取原站平账配置")
		return
	}
	cross := user.OrgID == configs["equipDepartmentOrgId"]
	if !cross && q.Dept != user.OrgID {
		fail(403, "当前账号只能处理本科室库存")
		return
	}
	limited := !cross && configs["pileLevelLimitQty"] != "" && configs["pileLevelLimitQty"] != "null"
	if save || action == "deduct" {
		s.levelAdjustMu.Lock()
		defer s.levelAdjustMu.Unlock()
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		fail(503, "三级库数据库不可用")
		return
	}
	readCtx, cancel := context.WithTimeout(ctx, service.QueryTimeout)
	page, err := readLevelAdjust(readCtx, service.DB, user.CorpID, q, save || action == "deduct")
	cancel()
	if err != nil {
		log.Printf("三级库平账查询失败 (%T)", err)
		fail(503, "读取三级库库存失败，请重试")
		return
	}
	if auto {
		plan, err := planLevelDeduction(page, q.Amount)
		if err != nil {
			fail(409, err.Error())
			return
		}
		if action == "preview" {
			respond(w, 200, plan)
			return
		}
		if q.Confirmed.Total != plan.Total || q.Confirmed.Remaining != plan.Remaining || !slices.Equal(q.Confirmed.Items, plan.Items) {
			fail(409, "库存或效期已变化，请重新预览减除明细")
			return
		}
		for _, item := range plan.Items {
			q.Changes = append(q.Changes, item.levelAdjustment)
		}
	} else if !save {
		for _, row := range page.Rows {
			for _, key := range []string{"qty", "version", "hisBatchId"} {
				row[key], _ = json.Marshal(epcText(row, key))
			}
		}
		respond(w, 200, map[string]any{"rows": page.Rows, "orgId": user.OrgID, "orgName": user.OrgName, "cross": cross, "limited": limited})
		return
	}
	rows, err := page.adjustedRows(q.Changes, limited)
	if err != nil {
		fail(409, err.Error())
		return
	}
	obj, err := s.SPD.DoJSON(ctx, login, http.MethodPost, levelAdjustPath+"saveStockLevelAdjust", rows)
	if err != nil || len(obj["code"]) == 0 {
		fail(502, "未确认平库单生成结果，请先在原站核对平账记录，避免重复提交")
		return
	}
	if epcText(obj, "code") != "0" {
		msg := epcText(obj, "msg", "message")
		if msg == "" {
			msg = "原站未确认操作成功"
		}
		fail(502, msg)
		return
	}
	respond(w, 200, map[string]int{"count": len(rows)})
}
