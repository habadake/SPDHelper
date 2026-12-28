package server

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/xlsx"
)

type changeDetailRequest struct {
	Page, Size                              int
	Kind, Keyword, Start, End, Bill, Status string
	Fields                                  []string
	Types                                   map[string]string
}

var changeDetailColumns = []string{"bill", "goods", "name", "spec", "his", "platform", "unit", "price", "status", "kind", "before", "after", "remark", "created", "effective", "maker", "reviewer", "manufacturer", "certificate"}
var changeDetailLabels = []string{"变更单ID", "耗材ID", "名称", "规格", "HIS编码", "省平台编码", "单位", "价格", "状态", "维护类型", "变更前", "变更后", "备注", "制单时间", "生效时间", "制单人", "审核人", "厂家", "注册证"}

func (q changeDetailRequest) filter() (string, []any, error) {
	from := " FROM hos_goods_chg_main m JOIN hos_goods_chg_sub s ON s.bill_id=m.id"
	if q.Keyword != "" {
		from += " LEFT JOIN hos_goods_info g ON g.id=s.hos_goods_id AND g.hos_id=m.hos_id"
	}
	from += " WHERE m.hos_id=?"
	args := []any{deptimport.CorpID}
	add := func(condition string, values ...any) { from += " AND " + condition; args = append(args, values...) }
	if q.Kind != "" {
		add("m.maintain_status=?", q.Kind)
	}
	if q.Status != "" {
		add("m.status=?", q.Status)
	}
	if q.Bill != "" {
		add("LOCATE(?,m.id)>0", q.Bill)
	}
	if q.Keyword != "" {
		add("(LOCATE(?,s.hos_goods_id)>0 OR LOCATE(?,g.goods_name)>0 OR LOCATE(?,g.goods_gg)>0)", q.Keyword, q.Keyword, q.Keyword)
	}
	for _, date := range []string{q.Start, q.End} {
		if date != "" {
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				return "", nil, fmt.Errorf("生效日期无效")
			}
		}
	}
	if q.End != "" && q.Start > q.End {
		return "", nil, fmt.Errorf("生效开始日期不能晚于结束日期")
	}
	if q.Start != "" {
		add("m.expired_date>=?", q.Start)
	}
	if q.End != "" {
		add("m.expired_date<DATE_ADD(?,INTERVAL 1 DAY)", q.End)
	}
	return from, args, nil
}

// Page the bill lines before looking up display fields.
const changeDetailSelect = `SELECT d.bill_id,SUBSTRING_INDEX(d.hos_goods_id,'-',-1),h.goods_name,h.goods_gg,
 h.erp_code,h.hit_code,d.unit,d.price,d.status,d.maintain_status,d.old_value,d.new_value,d.remark,
 DATE_FORMAT(d.fill_date,'%Y-%m-%d %H:%i:%s'),DATE_FORMAT(d.expired_date,'%Y-%m-%d %H:%i:%s'),
 COALESCE((SELECT ename FROM sys_user_org WHERE user_id=d.filler ORDER BY id LIMIT 1),d.filler),
 COALESCE((SELECT ename FROM sys_user_org WHERE user_id=d.reviewer_user ORDER BY id LIMIT 1),d.reviewer_user),
 h.hos_mfrs_name,(SELECT MAX(p.certificate_code) FROM prov_goods_info p WHERE p.erp_code=h.code AND p.prov_id=h.prov_id AND p.spd_goods_code=CONCAT('good-',h.spd_goods_code))
 FROM (SELECT s.id,s.bill_id,s.hos_goods_id,s.unit,s.price,s.old_value,s.new_value,s.remark,
 m.hos_id,m.status,m.maintain_status,m.fill_date,m.expired_date,m.filler,m.reviewer_user`
const changeDetailOrder = ` ORDER BY m.fill_date DESC,m.id DESC,s.id DESC LIMIT ? OFFSET ?) d
 LEFT JOIN hos_goods_info h ON h.id=d.hos_goods_id AND h.hos_id=d.hos_id
 ORDER BY d.fill_date DESC,d.bill_id DESC,d.id DESC`

type changeDictionary map[string]map[string]string

func readChangeDictionary(ctx context.Context, db *sql.DB, types map[string]string) (changeDictionary, error) {
	dict := changeDictionary{"status": {"10": "保存", "20": "提交", "30": "生效", "40": "驳回"}, "kind": types, "254": {"1": "易制毒", "2": "易制爆", "3": "易制毒易制爆"}}
	for _, k := range strings.Fields("10 11 20 21 30 31 40 41 50 51 52 53 54 55 56 70 71 100 101 250") {
		dict[k] = types
	}
	for _, k := range strings.Fields("113 115 259 260 263 265 266 267") {
		dict[k] = map[string]string{"0": "否", "1": "是"}
	}
	rows, err := db.QueryContext(ctx, `SELECT '107',id,kind_name FROM hos_kindcode WHERE id LIKE ?
 UNION ALL SELECT CASE UPPER(dict_id) WHEN 'DLLB' THEN '251' WHEN 'JGLB' THEN '252' WHEN 'CGFL' THEN '255'
 WHEN 'DICTONLINEKIND' THEN '256' WHEN 'KIND18' THEN '257' WHEN 'FYXL' THEN '258' WHEN 'ZRFS' THEN '264'
 WHEN 'SPZL' THEN '118' WHEN 'DICTISONLINE' THEN '105' END,val,ename FROM sys_dict_value
 WHERE dict_id IN ('DLLB','JGLB','CGFL','dictOnlineKind','kind18','FYXL','ZRFS','SPZL','dictIsOnline')`, deptimport.CorpID+"|%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v, label sql.NullString
		if err := rows.Scan(&k, &v, &label); err != nil {
			return nil, err
		}
		if dict[k.String] == nil {
			dict[k.String] = map[string]string{}
		}
		dict[k.String][v.String] = label.String
	}
	return dict, rows.Err()
}

func (dict changeDictionary) scan(rows *sql.Rows) (map[string]string, error) {
	values := make([]sql.NullString, len(changeDetailColumns))
	dest := make([]any, len(values))
	for i := range values {
		dest[i] = &values[i]
	}
	if err := rows.Scan(dest...); err != nil {
		return nil, err
	}
	row := make(map[string]string, len(values))
	for i, key := range changeDetailColumns {
		row[key] = values[i].String
	}
	for _, key := range []string{"before", "after", "status", "kind"} {
		group := key
		if key == "before" || key == "after" {
			group = row["kind"]
		}
		if label := dict[group][row[key]]; label != "" && row[key] != "" {
			row[key] = label
		}
	}
	return row, nil
}

func (s *Server) changeDetails(w http.ResponseWriter, r *http.Request) {
	var q changeDetailRequest
	service, session := s.detailRequest(w, r, &q)
	if service == nil {
		return
	}
	from, args, err := q.filter()
	if err != nil {
		detailFail(w, 400, err.Error())
		return
	}
	export := strings.HasSuffix(r.URL.Path, "/export")
	timeout := service.QueryTimeout
	headers := []string{"序号"}
	if export {
		timeout = service.ExportTimeout
		labels := map[string]string{}
		for i, key := range changeDetailColumns {
			labels[key] = changeDetailLabels[i]
		}
		for _, key := range q.Fields {
			if labels[key] == "" {
				detailFail(w, 400, "导出字段无效")
				return
			}
			headers = append(headers, labels[key])
			delete(labels, key)
		}
		if len(q.Fields) == 0 {
			detailFail(w, 400, "请选择导出字段")
			return
		}
		select {
		case s.exportSlots <- struct{}{}:
			defer func() { <-s.exportSlots }()
		default:
			detailFail(w, 429, "有导出任务正在执行，请稍后重试")
			return
		}
	} else if q.Page < 1 || q.Page > 100000000 || q.Size < 1 || q.Size > 500 {
		detailFail(w, 400, "分页参数无效")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	var total int
	if err := service.DB.QueryRowContext(ctx, "SELECT COUNT(*)"+from, args...).Scan(&total); err != nil {
		detailFail(w, 500, "变更明细统计失败")
		return
	}
	if export {
		if total == 0 {
			detailFail(w, 400, "没有可导出的数据")
			return
		}
		q.Page, q.Size = 1, total
	}
	dict, err := readChangeDictionary(ctx, service.DB, q.Types)
	if err != nil {
		detailFail(w, 500, "变更字典查询失败")
		return
	}
	rows, err := service.DB.QueryContext(ctx, changeDetailSelect+from+changeDetailOrder, append(args, q.Size, (q.Page-1)*q.Size)...)
	if err != nil {
		detailFail(w, 500, "变更明细查询失败")
		return
	}
	defer rows.Close()
	if !export {
		data := make([]map[string]string, 0, q.Size)
		for rows.Next() {
			row, err := dict.scan(rows)
			if err != nil {
				detailFail(w, 500, "读取变更明细失败")
				return
			}
			data = append(data, row)
		}
		if rows.Err() != nil {
			detailFail(w, 500, "读取变更明细失败")
			return
		}
		respond(w, 200, map[string]any{"total": total, "rows": data})
		return
	}
	progress := s.startReportProgress(r, session, total)
	defer progress.close()
	s.sendWorkbook(w, "产品变更明细", func(file io.Writer) error {
		return xlsx.WritePaged(file, headers, total, detailBatch, min(5, len(headers)), func(start, size int) ([][]string, error) {
			data := make([][]string, size)
			for i := range data {
				if !rows.Next() {
					if err := rows.Err(); err != nil {
						return nil, err
					}
					return nil, io.ErrUnexpectedEOF
				}
				row, err := dict.scan(rows)
				if err != nil {
					return nil, err
				}
				data[i] = []string{strconv.Itoa(start + i + 1)}
				for _, key := range q.Fields {
					data[i] = append(data[i], row[key])
				}
			}
			progress.update(start + size)
			return data, nil
		})
	})
}
