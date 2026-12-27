package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"path/filepath"

	_ "modernc.org/sqlite"
	"nimaime/spdhelper/internal/materials"
)

type materialTableLayout struct {
	Order     []int       `json:"order"`
	Hidden    []int       `json:"hidden"`
	Widths    map[int]int `json:"widths"`
	Sort      int         `json:"sort"`
	Direction string      `json:"direction"`
}

func validMaterialColumns(columns []int) bool {
	if len(columns) == 0 || len(columns) > len(materials.Columns) {
		return false
	}
	seen := make(map[int]bool, len(columns))
	for _, column := range columns {
		if column < 0 || column >= len(materials.Columns) || seen[column] {
			return false
		}
		seen[column] = true
	}
	return true
}

func (layout materialTableLayout) valid() bool {
	if len(layout.Order) != len(materials.Columns) || !validMaterialColumns(layout.Order) || len(layout.Hidden) >= len(materials.Columns) || (len(layout.Hidden) > 0 && !validMaterialColumns(layout.Hidden)) {
		return false
	}
	if layout.Sort < -1 || layout.Sort >= len(materials.Columns) || (layout.Sort == -1 && layout.Direction != "") || (layout.Sort >= 0 && layout.Direction != "asc" && layout.Direction != "desc") {
		return false
	}
	for column, width := range layout.Widths {
		if column < 0 || column >= len(materials.Columns) || width < 80 || width > 800 {
			return false
		}
	}
	return true
}

func (s *Server) materialLayout(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效，请重新登录"})
		return
	}
	var layout materialTableLayout
	if r.Method == http.MethodPut {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		decoder.DisallowUnknownFields()
		var extra any
		if decoder.Decode(&layout) != nil || decoder.Decode(&extra) != io.EOF || !layout.valid() {
			respond(w, 400, map[string]string{"message": "表格配置无效"})
			return
		}
	}
	db, err := sql.Open("sqlite", filepath.Join(s.Config.Server.DataDir, "user-preferences.sqlite"))
	if err != nil {
		s.layoutError(w, err)
		return
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := r.Context()
	if _, err = db.ExecContext(ctx, `PRAGMA busy_timeout = 5000`); err != nil {
		s.layoutError(w, err)
		return
	}
	if _, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS material_layouts (username TEXT PRIMARY KEY, configuration TEXT NOT NULL)`); err != nil {
		s.layoutError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		var raw string
		err = db.QueryRowContext(ctx, `SELECT configuration FROM material_layouts WHERE username = ?`, login.Username).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			respond(w, 200, nil)
			return
		}
		if err != nil {
			s.layoutError(w, err)
			return
		}
		if json.Unmarshal([]byte(raw), &layout) != nil || !layout.valid() {
			respond(w, 200, nil)
			return
		}
	} else {
		raw, _ := json.Marshal(layout)
		_, err = db.ExecContext(ctx, `INSERT INTO material_layouts (username, configuration) VALUES (?, ?) ON CONFLICT(username) DO UPDATE SET configuration = excluded.configuration`, login.Username, string(raw))
		if err != nil {
			s.layoutError(w, err)
			return
		}
	}
	respond(w, 200, layout)
}

func (s *Server) layoutError(w http.ResponseWriter, err error) {
	log.Printf("耗材表格配置操作失败 (%T)", err)
	respond(w, 503, map[string]string{"message": "表格配置暂时无法读取或保存，请稍后重试"})
}
