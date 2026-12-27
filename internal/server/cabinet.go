package server

import (
	"context"
	"database/sql"
	"errors"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

var cabinetDepts = map[string]string{"h00a2org-818": "妇儿麻醉科", "h00a2org-811": "手术室", "h00a2org-942": "放射介入室"}
var reportPages = regexp.MustCompile("report1_getTotalPage\\(\\) \\{\\s*return (\\d+)")
var reportCache = regexp.MustCompile("name=report1_cachedId value=([A-Za-z0-9_]+)")
var reportCells = regexp.MustCompile(`(?s)<td class="report1_2">(.*?)</td>`)

func cabinetReport(ctx context.Context, client *http.Client, base string, q url.Values) ([][]string, error) {
	form := url.Values{"rHosId": {"h00a2"}, "action": {"8"}, "startDate": {q.Get("start")}, "endDate": {q.Get("end")}, "deptUser": {cabinetDepts[q.Get("dept")]}, "uniqueCode": {""}, "goodsName": {""}, "udi": {""}, "rDeptId": {""}, "rBranchId": {""}, "rUserId": {""}}
	endpoint := base + "/reportCenter/reportJsp/queryReport.jsp?rpx=" + url.QueryEscape("00Dashboard/高值柜异常领用.rpx") + "&scroll=255"
	var rows [][]string
	for page, pages := 1, 1; page <= pages; page++ {
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint, strings.NewReader(form.Encode()))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		res, err := client.Do(req)
		if err != nil {
			return nil, err
		}
		raw, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
		res.Body.Close()
		if err != nil {
			return nil, err
		}
		body := string(raw)
		m := reportPages.FindStringSubmatch(body)
		cache := reportCache.FindStringSubmatch(body)
		if res.StatusCode != 200 || m == nil || cache == nil || !strings.Contains(body, `name=report1_currPage value="`+strconv.Itoa(page)+`"`) {
			return nil, errors.New("invalid cabinet report")
		}
		if page == 1 {
			pages, _ = strconv.Atoi(m[1])
			if pages > 500 {
				return nil, errors.New("report too large")
			}
		}
		form.Set("report1_cachedId", cache[1])
		form.Set("report1_currPage", strconv.Itoa(page+1))
		cells := reportCells.FindAllStringSubmatch(body, -1)
		if len(cells)%10 != 0 {
			return nil, errors.New("invalid cabinet columns")
		}
		for i := 0; i < len(cells); i += 10 {
			row := make([]string, 10)
			for j := range row {
				row[j] = strings.TrimSpace(strings.ReplaceAll(html.UnescapeString(cells[i+j][1]), " ", " "))
			}
			if row[0] != "" {
				rows = append(rows, row)
			}
		}
	}
	return rows, nil
}

// MySQL 5.7 has no JSON_TABLE. Bind the cabinet report as a derived table.
func cabinetPage(ctx context.Context, db *sql.DB, records [][]string, q url.Values, page, size int) ([]map[string]string, int, error) {
	out := []map[string]string{}
	if len(records) == 0 {
		return out, 0, nil
	}
	var parts []string
	var args []any
	for _, r := range records {
		parts = append(parts, "SELECT ? epc, ? receiver, ? goodsId, ? goodsName, ? spec, ? unit, ? maker, ? dept, ? taken")
		for _, i := range []int{0, 2, 3, 4, 5, 6, 7, 8, 9} {
			args = append(args, r[i])
		}
	}
	from := " FROM (" + strings.Join(parts, " UNION ALL ") + ") r "
	where := " WHERE r.dept IN ('妇儿麻醉科','手术室','放射介入室')"
	if d := q.Get("dept"); d != "" {
		where += " AND r.dept=?"
		args = append(args, cabinetDepts[d])
	}
	if start := q.Get("start"); start != "" {
		where += " AND r.taken>=?"
		args = append(args, start)
	}
	if end := q.Get("end"); end != "" {
		where += " AND r.taken<=?"
		args = append(args, end+" 23:59:59")
	}
	if p := strings.TrimSpace(q.Get("product")); p != "" {
		where += " AND (r.goodsId=? OR LOCATE(?,r.goodsName)>0)"
		args = append(args, p, p)
	}
	if code := strings.TrimSpace(q.Get("epc")); code != "" {
		where += " AND r.epc=?"
		args = append(args, strings.ToUpper(code))
	}
	var total int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*)"+from+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := db.QueryContext(ctx, "SELECT r.*,COALESCE(c.cname,'')"+from+" LEFT JOIN hos_goods_info g ON g.id=CONCAT('h00a2|hosGood-',r.goodsId) LEFT JOIN bas_company_info c ON c.id=g.prov_id"+where+" ORDER BY r.taken DESC,r.epc LIMIT ? OFFSET ?", append(args, size, (page-1)*size)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	keys := []string{"epc", "receiver", "goodsId", "goodsName", "spec", "unit", "maker", "dept", "taken", "supplier"}
	for rows.Next() {
		values := make([]string, len(keys))
		dest := make([]any, len(keys))
		for i := range values {
			dest[i] = &values[i]
		}
		if err = rows.Scan(dest...); err != nil {
			return nil, 0, err
		}
		row := map[string]string{}
		for i, k := range keys {
			row[k] = values[i]
		}
		out = append(out, row)
	}
	return out, total, rows.Err()
}

func (s *Server) cabinetExceptions(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	q := r.URL.Query()
	page, _ := strconv.Atoi(q.Get("page"))
	size, _ := strconv.Atoi(q.Get("size"))
	validDate := func(v string) bool { _, err := time.Parse(time.DateOnly, v); return v == "" || err == nil }
	if page < 1 || page > 1000000 || size < 1 || size > 200 || q.Get("dept") != "" && cabinetDepts[q.Get("dept")] == "" || !validDate(q.Get("start")) || !validDate(q.Get("end")) || q.Get("end") != "" && q.Get("start") > q.Get("end") {
		respond(w, 400, map[string]string{"message": "请检查科室、领用日期和分页参数"})
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		respond(w, 503, map[string]string{"message": "耗材数据库不可用"})
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	records, err := cabinetReport(r.Context(), s.SPD.BrowserClient(login), s.Config.SPD.BaseURL, q)
	if err != nil {
		respond(w, 502, map[string]string{"message": "无法读取高值柜异常领用报表，请检查登录状态或缩短日期范围"})
		return
	}
	rows, total, err := cabinetPage(r.Context(), service.DB, records, q, page, size)
	if err != nil {
		respond(w, 500, map[string]string{"message": "高值异常数据库查询失败"})
		return
	}
	respond(w, 200, map[string]any{"rows": rows, "total": total})
}
