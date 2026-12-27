package materials

import (
	"context"
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
	"nimaime/spdhelper/internal/config"
)

//go:embed query.sql
var baseSQL string

var Columns = []string{"物资ID", "HIS编码", "省平台编码", "启用", "带量", "采购", "临采", "名称", "规格", "物资类型", "财务分类", "单价", "省平台价格", "单位", "是否收费", "供应商", "厂家", "注册证号", "医保编码(27位)", "是否十八类", "十八类具体项", "院内招标时间", "录入时间", "最后更新时间", "曾用HIS编码", "备注"}

var ErrExportLimit = errors.New("导出数量超过上限")

type ValidationError struct{ Message string }

func (e *ValidationError) Error() string { return e.Message }

type Filter struct {
	PurMode                                                                string
	Keyword, HISCode                                                       string
	SPDID                                                                  string
	Name, Specification, Manufacturer, Certificate, TenderCode, SupplierID string
	Volume, Temporary, Purchasable, Stopped                                string
	Enabled                                                                string
	Page, PageSize                                                         int
}
type Result struct {
	Columns     []string   `json:"columns"`
	Rows        [][]string `json:"rows"`
	Total       int64      `json:"total"`
	Page        int        `json:"page"`
	PageSize    int        `json:"page_size"`
	SupplierIDs []string   `json:"supplier_ids"`
	FetchedAt   time.Time  `json:"fetched_at"`
}
type Repository interface {
	Search(context.Context, Filter) (Result, error)
	Export(context.Context, Filter) (Result, error)
	Suppliers(context.Context) ([]Supplier, error)
	Snapshot(context.Context, Filter) (Result, error)
}
type Service struct {
	DB                          *sql.DB
	QueryTimeout, ExportTimeout time.Duration
	MaxExportRows               int
}

func Open(c config.Config) (*Service, error) {
	d := mysql.NewConfig()
	d.User = c.Database.Username
	d.Passwd = c.Database.Password
	d.Net = "tcp"
	d.Addr = net.JoinHostPort(c.Database.Host, strconv.Itoa(c.Database.Port))
	d.DBName = c.Database.Name
	d.Timeout = 5 * time.Second
	d.ReadTimeout = time.Duration(c.Database.ExportTimeoutSeconds+10) * time.Second
	d.WriteTimeout = 10 * time.Second
	if e := d.Apply(mysql.Charset("utf8mb4", "utf8mb4_general_ci")); e != nil {
		return nil, e
	}
	// Keep prepared parameters enabled. Never concatenate user values into SQL.
	connector, e := mysql.NewConnector(d)
	if e != nil {
		return nil, e
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(6)
	db.SetMaxIdleConns(3)
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetConnMaxIdleTime(2 * time.Minute)
	return &Service{DB: db, QueryTimeout: time.Duration(c.Database.QueryTimeoutSeconds) * time.Second, ExportTimeout: time.Duration(c.Database.ExportTimeoutSeconds) * time.Second, MaxExportRows: c.Database.MaxExportRows}, nil
}

func ParseFilter(q url.Values) (Filter, error) {
	f := Filter{SPDID: strings.TrimSpace(q.Get("spd_id")), Name: strings.TrimSpace(q.Get("name")), Specification: strings.TrimSpace(q.Get("specification")), Manufacturer: strings.TrimSpace(q.Get("manufacturer")), Certificate: strings.TrimSpace(q.Get("certificate")), TenderCode: strings.TrimSpace(q.Get("tender_code")), SupplierID: strings.TrimSpace(q.Get("supplier_id")), Volume: q.Get("volume"), Temporary: q.Get("temporary"), Purchasable: q.Get("purchasable"), Stopped: q.Get("stopped"), Page: 1, PageSize: 50}
	if q.Get("supplier") != "" {
		return f, &ValidationError{"供应商筛选已更新，请刷新页面后重新选择供应商"}
	}
	f.Enabled = q.Get("enabled")
	f.PurMode = q.Get("pur_mode")
	switch f.PurMode {
	case "", "10", "20", "60":
	default:
		return f, &ValidationError{"物资类型无效"}
	}
	f.Keyword = strings.TrimSpace(q.Get("keyword"))
	f.HISCode = strings.ToUpper(strings.TrimSpace(q.Get("his_code")))
	if len(f.SupplierID) > 128 {
		return f, &ValidationError{"供应商 ID 无效"}
	}
	if f.SPDID != "" {
		for _, r := range f.SPDID {
			if r < '0' || r > '9' {
				return f, &ValidationError{"SPD ID 只能填写数字"}
			}
		}
		if _, e := strconv.ParseInt(f.SPDID, 10, 64); e != nil {
			return f, &ValidationError{"SPD ID 超出有效范围"}
		}
	}
	for _, v := range []string{f.Keyword, f.HISCode, f.Name, f.Specification, f.Manufacturer, f.Certificate, f.TenderCode} {
		if len([]rune(v)) > 500 {
			return f, &ValidationError{"筛选内容不能超过 500 个字符"}
		}
	}
	for _, v := range []string{f.Volume, f.Temporary, f.Purchasable, f.Stopped, f.Enabled} {
		if v != "" && v != "yes" && v != "no" {
			return f, &ValidationError{"状态筛选仅支持全部、是或否"}
		}
	}
	if f.Enabled != "" && f.Stopped != "" {
		return f, &ValidationError{"启用和停用筛选不能同时指定"}
	}
	if v := q.Get("page"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > 10000000 {
			return f, &ValidationError{"页码无效"}
		}
		f.Page = n
	}
	if v := q.Get("page_size"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || (n != 20 && n != 50 && n != 100 && n != 200) {
			return f, &ValidationError{"每页条数仅支持 20、50、100 或 200"}
		}
		f.PageSize = n
	}
	return f, nil
}

// Source predicates are applied before the reporting joins and aggregation.
func sourceQuery(f Filter) (string, []any) {
	conditions := []string{}
	args := []any{}
	if f.SPDID != "" {
		n, _ := strconv.ParseInt(f.SPDID, 10, 64)
		conditions = append(conditions, "CAST(SUBSTRING_INDEX(hgi.id, '-', -1) AS SIGNED) = ?")
		args = append(args, n)
	}
	escape := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	if f.Keyword != "" {
		parts := []string{"hgi.goods_name LIKE ? ESCAPE '!'", "hgi.goods_gg LIKE ? ESCAPE '!'", "CAST(CAST(SUBSTRING_INDEX(hgi.id, '-', -1) AS SIGNED) AS CHAR) LIKE ? ESCAPE '!'"}
		value := "%" + escape.Replace(f.Keyword) + "%"
		args = append(args, value, value, value)
		conditions = append(conditions, "("+strings.Join(parts, " OR ")+")")
	}
	for _, field := range []struct{ column, value string }{{"hgi.goods_name", f.Name}, {"hgi.goods_gg", f.Specification}, {"hgi.hos_mfrs_name", f.Manufacturer}, {"hgi.hit_code", f.TenderCode}} {
		if field.value != "" {
			conditions = append(conditions, field.column+" LIKE ? ESCAPE '!'")
			args = append(args, "%"+escape.Replace(field.value)+"%")
		}
	}
	if f.SupplierID != "" {
		conditions = append(conditions, "hgi.prov_id = ?")
		args = append(args, f.SupplierID)
	}
	if f.PurMode != "" {
		conditions = append(conditions, "hgi.pur_mode = ?")
		args = append(args, f.PurMode)
	}
	enabled := f.Enabled
	if enabled == "" && f.Stopped != "" {
		enabled = "yes"
		if f.Stopped == "yes" {
			enabled = "no"
		}
	}
	for _, field := range []struct{ column, value string }{{"hgi.flag", enabled}, {"hgi.can_purchase", f.Purchasable}, {"hgi.temp_purchase", f.Temporary}} {
		if field.value != "" {
			if field.value == "yes" {
				conditions = append(conditions, field.column+" = '1'")
			} else {
				conditions = append(conditions, "("+field.column+" IS NULL OR "+field.column+" <> '1')")
			}
		}
	}
	if f.Volume != "" {
		prefix := "EXISTS"
		if f.Volume == "no" {
			prefix = "NOT EXISTS"
		}
		conditions = append(conditions, prefix+` (SELECT 1 FROM hos_contract_item_list hcil_filter INNER JOIN hos_contract hc_filter ON hc_filter.id=hcil_filter.contract_id WHERE hcil_filter.hos_goods_id=hgi.id AND hc_filter.status='20' AND NOW()>=hc_filter.begin_date AND (hc_filter.end_date IS NULL OR NOW()<=hc_filter.end_date))`)
	}
	clause := ""
	if len(conditions) > 0 {
		clause = "WHERE " + strings.Join(conditions, " AND ")
	}
	query := strings.Replace(strings.TrimSpace(baseSQL), "/* goods_where */", clause, 1)
	join := "LEFT"
	certificateWhere := ""
	if f.Certificate != "" {
		join = "INNER"
		certificateWhere = "WHERE pgi.certificate_code LIKE ? ESCAPE '!'"
		args = append(args, "%"+escape.Replace(f.Certificate)+"%")
	}
	query = strings.Replace(query, "/* certificate_join */", join, 1)
	query = strings.Replace(query, "/* certificate_where */", certificateWhere, 1)
	if f.HISCode != "" {
		query += "\nWHERE BINARY UPPER(hgi.erp_code) = ? OR BINARY UPPER(his_code_chg.曾用HIS编码) LIKE ? ESCAPE '!'"
		code := strings.ToUpper(f.HISCode)
		args = append(args, code, "%"+escape.Replace(code)+"%")
	}
	return query, args
}

func (s *Service) Search(ctx context.Context, f Filter) (Result, error) {
	return s.query(ctx, f, true, false)
}
func (s *Service) Export(ctx context.Context, f Filter) (Result, error) {
	return s.query(ctx, f, false, true)
}
func (s *Service) Snapshot(ctx context.Context, f Filter) (Result, error) {
	return s.query(ctx, f, false, false)
}
func (s *Service) query(ctx context.Context, f Filter, paginate, export bool) (Result, error) {
	result := Result{Columns: append([]string(nil), Columns...), Rows: [][]string{}, SupplierIDs: []string{}, Page: f.Page, PageSize: f.PageSize}
	timeout := s.QueryTimeout
	if !paginate {
		timeout = s.ExportTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// Count and data use the same read-only snapshot so pagination remains consistent.
	tx, e := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true, Isolation: sql.LevelRepeatableRead})
	if e != nil {
		return result, e
	}
	defer tx.Rollback()
	query, args := sourceQuery(f)
	if paginate || export {
		if e = tx.QueryRowContext(ctx, "SELECT COUNT(*) FROM ("+query+") AS material_count", args...).Scan(&result.Total); e != nil {
			return result, e
		}
	}
	if export && result.Total > int64(s.MaxExportRows) {
		return result, fmt.Errorf("%w（当前 %d 条，上限 %d 条），请缩小筛选范围", ErrExportLimit, result.Total, s.MaxExportRows)
	}
	query += "\nORDER BY 1, 2, 18"
	if paginate {
		query += " LIMIT ? OFFSET ?"
		args = append(args, f.PageSize, int64(f.Page-1)*int64(f.PageSize))
	}
	rows, e := tx.QueryContext(ctx, query, args...)
	if e != nil {
		return result, e
	}
	cols, e := rows.Columns()
	if e != nil {
		rows.Close()
		return result, e
	}
	if len(cols) != len(Columns)+1 {
		rows.Close()
		return result, fmt.Errorf("耗材查询字段数量不匹配")
	}
	for rows.Next() {
		values := make([]sql.NullString, len(Columns)+1)
		dest := make([]any, len(values))
		for i := range values {
			dest[i] = &values[i]
		}
		if e = rows.Scan(dest...); e != nil {
			rows.Close()
			return result, e
		}
		record := make([]string, len(Columns))
		for i, v := range values[:len(Columns)] {
			if v.Valid {
				record[i] = v.String
			}
		}
		record[1] = strings.ToUpper(record[1])
		record[24] = strings.ToUpper(record[24])
		result.Rows = append(result.Rows, record)
		result.SupplierIDs = append(result.SupplierIDs, values[len(Columns)].String)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return result, e
	}
	if e = tx.Commit(); e != nil {
		return result, e
	}
	if !paginate {
		result.Total = int64(len(result.Rows))
	}
	result.FetchedAt = time.Now().UTC()
	return result, nil
}
