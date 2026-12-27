package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"os"
	"strconv"
	"time"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/xlsx"
)

func (s *Server) materialSnapshot(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Materials == nil {
		s.materialError(w, errors.New("数据库未初始化"))
		return
	}
	f, e := materials.ParseFilter(r.URL.Query())
	if e != nil {
		respond(w, 400, map[string]string{"message": e.Error()})
		return
	}
	result, e := s.Materials.Snapshot(r.Context(), f)
	if e != nil {
		s.materialError(w, e)
		return
	}
	respond(w, 200, result)
}

func (s *Server) materialExportLocal(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		respond(w, 415, map[string]string{"message": "请使用 JSON 请求"})
		return
	}
	select {
	case s.exportSlots <- struct{}{}:
		defer func() { <-s.exportSlots }()
	default:
		respond(w, 429, map[string]string{"message": "有导出任务正在执行，请稍后重试"})
		return
	}
	var input struct {
		Rows    [][]string `json:"rows"`
		Columns []int      `json:"columns,omitempty"`
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128*1024*1024))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&input); e != nil {
		respond(w, 400, map[string]string{"message": "导出内容无效或超过大小限制"})
		return
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		respond(w, 400, map[string]string{"message": "导出内容无效"})
		return
	}
	maxRows := s.Config.Database.MaxExportRows
	if maxRows == 0 {
		maxRows = 50000
	}
	if len(input.Rows) > maxRows {
		respond(w, 422, map[string]string{"message": "导出数量超过上限，请缩小筛选范围"})
		return
	}
	for _, row := range input.Rows {
		if len(row) != len(materials.Columns) {
			respond(w, 400, map[string]string{"message": "导出字段数量不匹配"})
			return
		}
		for _, cell := range row {
			if len([]rune(cell)) > 32767 {
				respond(w, 400, map[string]string{"message": "单个单元格内容过长，无法导出"})
				return
			}
		}
	}
	columns := materials.Columns
	if input.Columns != nil {
		if !validMaterialColumns(input.Columns) {
			respond(w, 400, map[string]string{"message": "导出字段配置无效"})
			return
		}
		columns = make([]string, len(input.Columns))
		for i, column := range input.Columns {
			columns[i] = materials.Columns[column]
		}
		for i, row := range input.Rows {
			projected := make([]string, len(input.Columns))
			for j, column := range input.Columns {
				projected[j] = row[column]
			}
			input.Rows[i] = projected
		}
	}
	s.sendMaterialWorkbook(w, materials.Result{Columns: columns, Rows: input.Rows})
}

// Business APIs verify both the local session and its current upstream validity.
func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) bool {
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "请先登录"})
		return false
	}
	v, e := s.Store.Get(cookie.Value)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "登录已过期，请重新登录"})
		return false
	}
	if e = s.SPD.Validate(r.Context(), v); e != nil {
		if errors.Is(e, spd.ErrAuth) {
			s.Store.Delete(cookie.Value)
			s.clearCookie(w)
		}
		s.upstreamError(w, e)
		return false
	}
	if e = s.Store.Update(cookie.Value, v); e != nil {
		respond(w, 401, map[string]string{"message": "会话已失效，请重新登录"})
		return false
	}
	return true
}
func (s *Server) materialSearch(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Materials == nil {
		s.materialError(w, errors.New("数据库未初始化"))
		return
	}
	f, e := materials.ParseFilter(r.URL.Query())
	if e != nil {
		respond(w, 400, map[string]string{"message": e.Error()})
		return
	}
	result, e := s.Materials.Search(r.Context(), f)
	if e != nil {
		s.materialError(w, e)
		return
	}
	respond(w, 200, result)
}
func (s *Server) materialSuppliers(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Materials == nil {
		s.materialError(w, errors.New("数据库未初始化"))
		return
	}
	suppliers, e := s.Materials.Suppliers(r.Context())
	if e != nil {
		s.materialError(w, e)
		return
	}
	respond(w, 200, map[string]any{"suppliers": suppliers})
}
func (s *Server) materialExport(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Materials == nil {
		s.materialError(w, errors.New("数据库未初始化"))
		return
	}
	f, e := materials.ParseFilter(r.URL.Query())
	if e != nil {
		respond(w, 400, map[string]string{"message": e.Error()})
		return
	}
	select {
	case s.exportSlots <- struct{}{}:
		defer func() { <-s.exportSlots }()
	default:
		respond(w, 429, map[string]string{"message": "有导出任务正在执行，请稍后重试"})
		return
	}
	result, e := s.Materials.Export(r.Context(), f)
	if e != nil {
		s.materialError(w, e)
		return
	}
	s.sendMaterialWorkbook(w, result)
}
func (s *Server) sendMaterialWorkbook(w http.ResponseWriter, result materials.Result) {
	s.sendWorkbook(w, "耗材导出表("+strconv.Itoa(len(result.Rows))+"条)", func(file io.Writer) error {
		return xlsx.Write(file, result.Columns, result.Rows)
	})
}

func (s *Server) sendWorkbook(w http.ResponseWriter, name string, write func(io.Writer) error) {
	file, e := os.CreateTemp("", "spdhelper-materials-*.xlsx")
	if e != nil {
		s.materialError(w, e)
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()
	if e = write(file); e != nil {
		s.materialError(w, e)
		return
	}
	info, e := file.Stat()
	if e != nil {
		s.materialError(w, e)
		return
	}
	if _, e = file.Seek(0, 0); e != nil {
		s.materialError(w, e)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name + "_" + time.Now().Format("20060102_150405") + ".xlsx"}))
	// Do not delegate conditional handling to ServeContent: every export is a new, authenticated snapshot.
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	_, _ = file.WriteTo(w)
}
func (s *Server) materialError(w http.ResponseWriter, e error) {
	if errors.Is(e, materials.ErrExportLimit) {
		respond(w, 422, map[string]string{"message": e.Error()})
		return
	}
	// Database driver messages can include infrastructure details; never send them to the browser.
	log.Printf("耗材查询失败 (%T)", e)
	respond(w, 503, map[string]string{"message": "耗材查询失败，请检查数据库连接、查询权限或稍后重试"})
}
