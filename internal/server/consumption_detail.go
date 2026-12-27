package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/materials"
)

//go:embed consumption_detail.sql
var detailSQL string

const detailBatch = 500
const detailBill = "CASE WHEN t.pur_mode IN (10,60) THEN t.out_billid ELSE t.goods_code END"

type detailFilter struct {
	summaryFilter
	Stock []string `json:"stock_department_ids"`
	Bill  string   `json:"bill"`
}

func (f detailFilter) query() (string, []any, error) {
	where, args, err := f.conditions(true)
	if err != nil {
		return "", nil, err
	}
	if len(f.Stock) > 0 {
		where += " AND t.out_dept_id IN (?" + strings.Repeat(",?", len(f.Stock)-1) + ")"
		for _, id := range f.Stock {
			args = append(args, id)
		}
	}
	if bill := strings.TrimSpace(f.Bill); bill != "" {
		where += " AND " + detailBill + " LIKE ?"
		args = append(args, "%"+bill+"%")
	}
	query, _, _ := strings.Cut(detailSQL, "-- page")
	if f.Charging != "" || strings.TrimSpace(f.Manufacturer) != "" {
		query = strings.Replace(query, "/* product filter */", "LEFT JOIN hos_goods_info g ON g.id = t.hos_goods_id", 1)
	}
	return strings.Replace(query, "/* filters */", where, 1), args, nil
}

// Cache only row references. Patient data is read for the requested page only.
type detailKey struct{ ID, UseID, Dept string }
type detailIndex struct {
	Token string
	Keys  []detailKey
}

type detailPosition struct {
	detailKey
	Goods uint64
	Date  string
}

func buildDetailIndex(ctx context.Context, service *materials.Service, query string, args []any) (*detailIndex, error) {
	prepare, finish := context.WithTimeout(ctx, service.QueryTimeout)
	stmt, err := service.DB.PrepareContext(prepare, query)
	finish()
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	var positions []detailPosition
	offset := 0
	// Seek to the last timestamp, skipping only rows already read at that second.
	// This avoids re-sorting and scanning all preceding days on each export page.
	for {
		batch, cancel := context.WithTimeout(ctx, service.QueryTimeout)
		rows, err := stmt.QueryContext(batch, append(args, detailBatch, offset)...)
		if err != nil {
			cancel()
			return nil, err
		}
		count := 0
		for rows.Next() {
			var p detailPosition
			var goods sql.Null[uint64]
			if err = rows.Scan(&p.ID, &p.Date, &p.Dept, &goods, &p.UseID); err != nil {
				rows.Close()
				cancel()
				return nil, err
			}
			p.Goods = goods.V
			positions = append(positions, p)
			if args[0] != p.Date {
				args[0] = p.Date
				offset = 0
			}
			offset++
			count++
		}
		rows.Close()
		cancel()
		if err = rows.Err(); err != nil {
			return nil, err
		}
		if count < detailBatch {
			break
		}
	}
	// Same ASC order as the summary report, with newest consumption first in a tie.
	slices.SortFunc(positions, func(a, b detailPosition) int {
		if a.Dept != b.Dept {
			return strings.Compare(a.Dept, b.Dept)
		}
		if a.Goods < b.Goods {
			return -1
		}
		if a.Goods > b.Goods {
			return 1
		}
		if a.Date != b.Date {
			return strings.Compare(b.Date, a.Date)
		}
		if a.ID != b.ID {
			return strings.Compare(a.ID, b.ID)
		}
		return strings.Compare(a.UseID, b.UseID)
	})
	idx := &detailIndex{Token: rand.Text(), Keys: make([]detailKey, len(positions))}
	for i, p := range positions {
		idx.Keys[i] = p.detailKey
	}
	return idx, nil
}

type detailRow map[string]any

func readDetailPage(ctx context.Context, db *sql.DB, keys []detailKey) ([]detailRow, error) {
	result := make([]detailRow, 0, len(keys))
	if len(keys) == 0 {
		return result, nil
	}
	if len(keys) > detailBatch {
		return nil, errors.New("明细页超过 500 条")
	}
	// Preserve the order and the exact billing link even for repeated balance IDs.
	parts := make([]string, len(keys))
	args := make([]any, 0, len(keys)*3+1)
	for i, k := range keys {
		parts[i] = fmt.Sprintf("SELECT ? AS row_id, ? AS use_id, ? AS dept, %d AS seq", i)
		args = append(args, k.ID, k.UseID, k.Dept)
	}
	_, query, _ := strings.Cut(detailSQL, "-- page")
	query = strings.Replace(query, "/* bill */", detailBill, 1)
	query = strings.Replace(query, "/* keys */", strings.Join(parts, " UNION ALL "), 1)
	rows, err := db.QueryContext(ctx, query, append(args, len(keys))...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	cells := make([]sql.NullString, len(cols))
	dest := make([]any, len(cols))
	for i := range cells {
		dest[i] = &cells[i]
	}
	for rows.Next() {
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		row := make(detailRow, len(cols))
		for i, col := range cols {
			if !cells[i].Valid {
				row[col] = nil
				continue
			}
			switch col {
			case "price", "qty", "amount":
				n, err := strconv.ParseFloat(cells[i].String, 64)
				if err != nil {
					return nil, err
				}
				row[col] = n
			default:
				row[col] = cells[i].String
			}
		}
		result = append(result, row)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(result) != len(keys) {
		return nil, errors.New("明细已变动")
	}
	return result, nil
}

func detailFail(w http.ResponseWriter, status int, msg string) {
	respond(w, status, map[string]string{"message": msg})
}

func (s *Server) detailRequest(w http.ResponseWriter, r *http.Request, input any) (*materials.Service, string) {
	if !s.requireSession(w, r) {
		return nil, ""
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if decoder.Decode(input) != nil {
		detailFail(w, 400, "消耗明细请求无效")
		return nil, ""
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		detailFail(w, 503, "耗材数据库不可用")
		return nil, ""
	}
	cookie, _ := r.Cookie(cookieName)
	return service, cookie.Value
}

func (s *Server) getDetailIndex(w http.ResponseWriter, session, token string) *detailIndex {
	value, ok := s.detailIndexes.Load(session)
	if !ok || value.(*detailIndex).Token != token {
		detailFail(w, 409, "查询已过期，请重新查询消耗明细")
		return nil
	}
	return value.(*detailIndex)
}

func (s *Server) consumptionDetail(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Filters *detailFilter `json:"filters"`
		Token   string        `json:"query_id"`
		Page    int           `json:"page"`
		Size    int           `json:"page_size"`
	}
	service, session := s.detailRequest(w, r, &input)
	if service == nil {
		return
	}
	if input.Page < 1 || input.Size < 1 || input.Size > detailBatch {
		detailFail(w, 400, "页码或每页条数无效，每页最多 500 条")
		return
	}
	var idx *detailIndex
	if input.Filters != nil {
		query, args, err := input.Filters.query()
		if err != nil {
			detailFail(w, 400, err.Error())
			return
		}
		// The browser allows 380s for a report. Individual SQL requests remain
		// bounded by QueryTimeout, even when collecting a full year of keys.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(380 * time.Second))
		idx, err = buildDetailIndex(r.Context(), service, query, args)
		if err != nil {
			log.Printf("消耗明细索引查询失败 (%T)", err)
			detailFail(w, 503, "消耗明细查询失败，请检查数据库连接或缩小范围后重试")
			return
		}
	} else {
		idx = s.getDetailIndex(w, session, input.Token)
		if idx == nil {
			return
		}
	}
	total := len(idx.Keys)
	if input.Page > max(1, (total+input.Size-1)/input.Size) {
		detailFail(w, 400, "页码超出范围")
		return
	}
	start := (input.Page - 1) * input.Size
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	defer cancel()
	rows, err := readDetailPage(ctx, service.DB, idx.Keys[start:min(total, start+input.Size)])
	if err != nil {
		log.Printf("消耗明细读取失败 (%T)", err)
		detailFail(w, 503, "消耗明细读取失败，请重新查询")
		return
	}
	if input.Filters != nil {
		s.detailIndexes.Store(session, idx)
		// Capture just the token so a new query can release the previous index immediately.
		token := idx.Token
		time.AfterFunc(30*time.Minute, func() {
			if current, ok := s.detailIndexes.Load(session); ok && current.(*detailIndex).Token == token {
				s.detailIndexes.CompareAndDelete(session, current)
			}
		})
	}
	respond(w, 200, map[string]any{"query_id": idx.Token, "total": total, "rows": rows})
}
