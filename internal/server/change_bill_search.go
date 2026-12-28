package server

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const changeBillMaker = "COALESCE((SELECT ename FROM sys_user_org WHERE user_id=m.filler ORDER BY id LIMIT 1),m.filler)"

type changeBillPage struct {
	Total int                 `json:"total"`
	Data  []map[string]string `json:"data"`
}

// Match detail lines with EXISTS so both the count and page contain unique bills.
func searchChangeBills(ctx context.Context, db *sql.DB, hosID string, query map[string]any, page, size int) (*changeBillPage, error) {
	value := func(key string) string {
		if query[key] == nil {
			return ""
		}
		return strings.TrimSpace(fmt.Sprint(query[key]))
	}
	keyword := value("keyword")
	from := ` FROM hos_goods_chg_main m WHERE m.hos_id=? AND EXISTS (
 SELECT 1 FROM hos_goods_chg_sub s
 LEFT JOIN hos_goods_info g ON g.id=s.hos_goods_id AND g.hos_id=?
 WHERE s.bill_id=m.id AND (LOCATE(?,SUBSTRING_INDEX(s.hos_goods_id,'-',-1))>0
 OR LOCATE(?,g.goods_name)>0 OR LOCATE(?,g.goods_gg)>0))`
	args := []any{hosID, hosID, keyword, keyword, keyword}
	for _, field := range []struct{ key, condition string }{
		{"id", "LOCATE(?,m.id)>0"},
		{"fillName", "LOCATE(?," + changeBillMaker + ")>0"},
		{"status", "m.status=?"},
		{"maintainStatus", "m.maintain_status=?"},
		{"sFillDate", "m.fill_date>=?"},
		{"eFillDate", "m.fill_date<DATE_ADD(?,INTERVAL 1 DAY)"},
	} {
		if v := value(field.key); v != "" {
			from += " AND " + field.condition
			args = append(args, v)
		}
	}
	result := &changeBillPage{Data: []map[string]string{}}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*)"+from, args...).Scan(&result.Total); err != nil {
		return nil, err
	}
	offset := (page - 1) * size
	if offset >= result.Total {
		return result, nil
	}
	const columns = `SELECT m.id,m.version,m.maintain_status,m.status,DATE_FORMAT(m.fill_date,'%Y-%m-%d %H:%i:%s'),
 ` + changeBillMaker + `,COALESCE((SELECT ename FROM sys_user_org WHERE user_id=m.reviewer_user ORDER BY id LIMIT 1),m.reviewer_user),
 m.review,DATE_FORMAT(m.expired_date,'%Y-%m-%d %H:%i:%s')`
	rows, err := db.QueryContext(ctx, columns+from+" ORDER BY m.fill_date DESC,m.id DESC LIMIT ? OFFSET ?", append(args, size, offset)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := []string{"id", "version", "maintainStatus", "status", "fillDate", "fillName", "reviewerUser", "review", "expiredDate"}
	values := make([]sql.NullString, len(keys))
	dest := make([]any, len(keys))
	for i := range values {
		dest[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		bill := make(map[string]string, len(keys))
		for i, key := range keys {
			bill[key] = values[i].String
		}
		result.Data = append(result.Data, bill)
	}
	return result, rows.Err()
}
