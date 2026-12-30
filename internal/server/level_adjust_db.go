package server

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"strings"
)

//go:embed level_adjust.sql
var levelAdjustSQL string

// These fields belong to the stock record forwarded to the original write endpoint.
const levelAdjustPostingColumns = `,
    s.p_row_id AS pRowId,
    s.stoc_id AS stocId,
    s.stockpile_id AS stockpileId,
    s.goods_type AS goodsType,
    s.interface_type AS interfaceType,
    s.goods_his_code AS goodsHisCode,
    s.goods_his_code AS hisErpCode,
    g.general_name AS generalName,
    g.icd_code AS icdCode,
    s.push_qty AS pushQty,
    s.taking_qty AS takingQty,
    s.status AS status,
    SUBSTR(s.push_datetime, 1, 19) AS pushDatetime,
    SUBSTR(s.last_update_datetime, 1, 19) AS lastUpdateDatetime,
    s.data_type AS dataType,
    s.is_packet AS isPacket,
    s.charging AS charging,
    s.cost_dept_id AS costDeptId`

func readLevelAdjust(ctx context.Context, db stockQuerier, corp string, q levelAdjustRequest, posting bool) (levelAdjustPage, error) {
	query := levelAdjustSQL
	if posting {
		query = strings.Replace(query, "/* posting columns */", levelAdjustPostingColumns, 1)
	}
	args := []any{corp, q.Dept}
	switch {
	case len(q.Changes) > 0:
		query += " AND s.id IN (?" + strings.Repeat(",?", len(q.Changes)-1) + ")"
		for _, change := range q.Changes {
			args = append(args, change.ID)
		}
	case q.GoodsID != "":
		query += " AND s.goods_id = ?"
		args = append(args, q.GoodsID)
	default:
		if q.Charging != "" {
			// Match the material-level charging classification used by the inventory summary.
			query += " AND (CASE WHEN g.charging = '1' THEN '1' ELSE '0' END) = ?"
			args = append(args, q.Charging)
		}
		switch q.Zero {
		case "0":
			query += " AND s.qty <> 0"
		case "1":
			query += " AND s.qty = 0"
		}
		if word := strings.TrimSpace(q.Keyword); word != "" {
			query += ` AND (
    INSTR(LOWER(s.goods_id), LOWER(?)) > 0
    OR INSTR(LOWER(COALESCE(NULLIF(s.goods_name, ''), g.goods_name)), LOWER(?)) > 0
    OR INSTR(LOWER(COALESCE(NULLIF(s.goods_gg, ''), g.goods_gg)), LOWER(?)) > 0
)`
			args = append(args, word, word, word)
		}
	}
	query += " ORDER BY s.id"
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return levelAdjustPage{}, err
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		return levelAdjustPage{}, err
	}
	values := make([]sql.NullString, len(columns))
	dest := make([]any, len(columns))
	for i := range dest {
		dest[i] = &values[i]
	}
	result := levelAdjustPage{Rows: []map[string]json.RawMessage{}}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return levelAdjustPage{}, err
		}
		row := make(map[string]json.RawMessage, len(columns))
		for i, key := range columns {
			value := values[i]
			switch {
			case !value.Valid:
				row[key] = json.RawMessage("null")
			case levelAdjustNumericColumn(key):
				row[key] = json.RawMessage(value.String)
			default:
				row[key], _ = json.Marshal(value.String)
			}
		}
		result.Rows = append(result.Rows, row)
	}
	return result, rows.Err()
}

func levelAdjustNumericColumn(key string) bool {
	switch key {
	case "version", "qty", "useQty", "returnQty", "price", "hisLsPrice", "perQty", "hisBatchId",
		"prowId", "pRowId", "goodsType", "interfaceType", "pushQty", "takingQty", "status", "dataType":
		return true
	default:
		return false
	}
}
