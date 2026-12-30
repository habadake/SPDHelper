package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sijms/go-ora/v2"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
)

type spcRow struct {
	ID       string `json:"id"`
	HISCode  string `json:"hisCode"`
	Name     string `json:"name"`
	Spec     string `json:"spec"`
	Maker    string `json:"maker"`
	Supplier string `json:"supplier"`
	Price    string `json:"price"`
	Unit     string `json:"unit"`
	SPC101   string `json:"spc101"`
	SPC102   string `json:"spc102"`

	goodsID, supplierID, goodsCode, pinyin, made, makerID       string
	kind, purchaseMode, insuranceCode, managementKind, charging string
}

const spcMaterialQuery = `
SELECT h.id, COALESCE(h.erp_code, ''), COALESCE(h.goods_name, ''),
       COALESCE(h.goods_gg, ''), COALESCE(h.hos_mfrs_name, ''), COALESCE(b.cname, ''),
       COALESCE(h.price, 0), COALESCE(h.unit, ''), COALESCE(h.prov_id, ''),
       COALESCE(h.code, ''), COALESCE(SUBSTR(h.short_pinyin, 1, 4), ''),
       COALESCE(h.made, ''), COALESCE(SUBSTRING_INDEX(h.mfrs_id, '-', -1), ''),
       COALESCE(k.kind_name, ''), COALESCE(h.pur_mode, ''), COALESCE(h.icd_code, ''),
       COALESCE(e.manager_kind, ''), COALESCE(h.charging, 0)
FROM hos_goods_info h
LEFT JOIN bas_company_info b ON b.id = h.prov_id
LEFT JOIN hos_kindcode k ON k.id = h.lbsx
LEFT JOIN hos_goods_info_ext e ON e.goods_id = h.id
WHERE h.id IN (`

const spcGoodsPrefix = deptimport.CorpID + "|hosGood-"

func spcIDs(input []string) ([]spcRow, error) {
	rows := make([]spcRow, 0, len(input))
	seen := make(map[string]bool, len(input))
	for index, raw := range input {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		number := strings.TrimPrefix(id, spcGoodsPrefix)
		if len(number) > 20 || strings.Trim(number, "0123456789") != "" || strings.TrimLeft(number, "0") == "" {
			return nil, fmt.Errorf("第 %d 条物资 ID 格式无效", index+1)
		}
		key := spcGoodsPrefix + strings.TrimLeft(number, "0")
		if !seen[key] {
			rows = append(rows, spcRow{ID: id, goodsID: key})
			seen[key] = true
		}
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("没有可查询的物资 ID")
	}
	return rows, nil
}

func readSPCMaterials(ctx context.Context, db *sql.DB, input []spcRow) error {
	positions := make(map[string]int, len(input))
	for index := range input {
		row := &input[index]
		positions[row.goodsID] = index
		row.SPC101, row.SPC102 = "未找到物资", "未找到物资"
	}
	// Keep each lookup bounded and use the indexed full SPD ID from both Excel ID formats.
	const queryBatchSize = 1000
	for begin := 0; begin < len(input); begin += queryBatchSize {
		batch := input[begin:min(begin+queryBatchSize, len(input))]
		args := make([]any, len(batch))
		for i, row := range batch {
			args[i] = row.goodsID
		}
		query := spcMaterialQuery + strings.Repeat("?,", len(args)-1) + "?)"
		if err := scanSPCMaterials(ctx, db, input, positions, query, args); err != nil {
			return err
		}
	}
	return nil
}

func scanSPCMaterials(ctx context.Context, db *sql.DB, input []spcRow, positions map[string]int, query string, args []any) error {
	results, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer results.Close()
	for results.Next() {
		var row spcRow
		if err := results.Scan(&row.goodsID, &row.HISCode, &row.Name, &row.Spec, &row.Maker,
			&row.Supplier, &row.Price, &row.Unit, &row.supplierID, &row.goodsCode, &row.pinyin,
			&row.made, &row.makerID, &row.kind, &row.purchaseMode, &row.insuranceCode,
			&row.managementKind, &row.charging); err != nil {
			return err
		}
		index, found := positions[row.goodsID]
		if !found {
			continue
		}
		row.ID = input[index].ID
		row.SPC101, row.SPC102 = "待执行", "待执行"
		if input[index].SPC101 != "未找到物资" {
			row.SPC101, row.SPC102 = "物资资料关联重复", "物资资料关联重复"
		} else {
			if row.supplierID == "" || row.Supplier == "" {
				row.SPC101 = "缺少供应商资料"
			}
			if strings.TrimSpace(row.HISCode) == "" {
				row.SPC102 = "缺少 HIS 编码"
			}
		}
		input[index] = row
	}
	return results.Err()
}

const (
	spc101SQL = `BEGIN INSURANCE.spd_spc101(:1,:2,:3,:4,:5,:6,:7,:8,:9,:10,:11,:12,:13,:14,:15,:16,:17,:18,:19,:20,:21,:22); END;`
	spc102SQL = `BEGIN INSURANCE.spd_spc102(:1,:2,:3,:4,:5,:6,:7,:8,:9,:10); END;`
)

func openHISOracle(cfg config.HISOracle) (*sql.DB, error) {
	timeout := strconv.Itoa(cfg.TimeoutSeconds)
	dsn := go_ora.BuildUrl(cfg.Host, cfg.Port, cfg.ServiceName, cfg.Username, cfg.Password,
		map[string]string{"CONNECTION TIMEOUT": timeout, "TIMEOUT": timeout})
	return sql.Open("oracle", dsn)
}

func callSPC(ctx context.Context, conn *sql.Conn, timeout time.Duration, statement string, args ...any) string {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return "未执行 · 无法开启 HIS 事务"
	}
	defer tx.Rollback()
	var code, description, details sql.NullString
	_, err = tx.ExecContext(ctx, statement, append(args,
		go_ora.Out{Dest: &code, Size: 128}, go_ora.Out{Dest: &description, Size: 32767},
		go_ora.Out{Dest: &details, Size: 32767})...)
	if err != nil {
		return "执行异常 · 请核对 HIS"
	}
	code.String = strings.TrimSpace(code.String)
	message := strings.TrimSpace(description.String)
	if message == "" {
		message = strings.TrimSpace(details.String)
	}
	if code.String != "0" {
		if tx.Rollback() != nil || code.String == "" {
			return "结果待确认 · 请核对 HIS"
		}
		return strings.TrimSpace("失败 · " + code.String + " " + message)
	}
	if err := tx.Commit(); err != nil {
		return "提交结果待确认 · 请核对 HIS"
	}
	if message != "" {
		return "成功 · " + message
	}
	return "成功"
}

func retrySPCRow(ctx context.Context, conn *sql.Conn, timeout time.Duration, row *spcRow) {
	if row.SPC101 == "待执行" {
		row.SPC101 = callSPC(ctx, conn, timeout, spc101SQL, row.goodsID, row.supplierID, row.Supplier, row.goodsCode, row.Name,
			row.pinyin, row.Spec, row.made, row.makerID, row.Maker, row.Unit, row.Price, row.kind, row.kind,
			row.purchaseMode, row.insuranceCode, row.HISCode, row.managementKind, row.charging)
	}
	if row.SPC102 == "待执行" && ctx.Err() == nil {
		row.SPC102 = callSPC(ctx, conn, timeout, spc102SQL, row.HISCode, row.insuranceCode, row.managementKind,
			row.kind, row.charging, row.Maker, row.goodsID)
	}
}

func (s *Server) spcRetry(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	var request struct {
		IDs []string `json:"ids"`
	}
	if !decodePermissionInput(w, r, &request) {
		return
	}
	rows, err := spcIDs(request.IDs)
	if err != nil {
		permissionError(w, 400, err.Error())
		return
	}
	service, ok := s.Materials.(*materials.Service)
	if !ok || service.DB == nil {
		permissionError(w, 503, "SPD 数据库不可用")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), service.QueryTimeout)
	err = readSPCMaterials(ctx, service.DB, rows)
	cancel()
	if err != nil {
		permissionError(w, 502, "查询 SPD 物资资料失败")
		return
	}
	if r.URL.Path == "/api/spc-retry/preview" {
		respond(w, 200, rows)
		return
	}
	s.runSPCRetry(w, r, rows)
}

func (s *Server) runSPCRetry(w http.ResponseWriter, r *http.Request, rows []spcRow) {
	cfg := s.Config.HISOracle
	if cfg.Host == "" {
		permissionError(w, 503, "请先在应用配置中填写 HIS Oracle 数据库")
		return
	}
	if !s.spcRetryMu.TryLock() {
		permissionError(w, 409, "已有 SPC 重推正在执行")
		return
	}
	defer s.spcRetryMu.Unlock()
	db, err := openHISOracle(cfg)
	if err != nil {
		permissionError(w, 503, "HIS Oracle 配置无效")
		return
	}
	defer db.Close()
	timeout := time.Duration(cfg.TimeoutSeconds) * time.Second
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	conn, err := db.Conn(ctx)
	cancel()
	if err != nil {
		permissionError(w, 502, "无法连接 HIS Oracle，请检查连接配置和网络")
		return
	}
	defer conn.Close()

	// Stream completed rows to preserve their results if the batch is interrupted.
	response := http.NewResponseController(w)
	w.Header().Set("Content-Type", "application/x-ndjson; charset=utf-8")
	encoder := json.NewEncoder(w)
	if err := response.Flush(); err != nil {
		return
	}
	for i := range rows {
		if r.Context().Err() != nil {
			return
		}
		_ = response.SetWriteDeadline(time.Now().Add(2*timeout + 15*time.Second))
		retrySPCRow(r.Context(), conn, timeout, &rows[i])
		if encoder.Encode(rows[i]) != nil || response.Flush() != nil {
			return
		}
	}
}
