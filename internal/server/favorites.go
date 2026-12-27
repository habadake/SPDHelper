package server

import (
	"database/sql"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"path/filepath"
	"regexp"
)

var favoritePageID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)

func (s *Server) favorites(w http.ResponseWriter, r *http.Request) {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		respond(w, http.StatusUnauthorized, map[string]string{"message": "请先登录"})
		return
	}
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, http.StatusUnauthorized, map[string]string{"message": "登录已失效，请重新登录"})
		return
	}
	page := r.PathValue("page")
	var order []string
	if r.Method == http.MethodPut && page == "" {
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16384))
		if err := decoder.Decode(&order); err != nil || order == nil || decoder.Decode(new(any)) != io.EOF {
			respond(w, http.StatusBadRequest, map[string]string{"message": "收藏夹顺序无效"})
			return
		}
		seen := make(map[string]bool, len(order))
		for _, id := range order {
			if id == "overview" || !favoritePageID.MatchString(id) || seen[id] {
				respond(w, http.StatusBadRequest, map[string]string{"message": "收藏夹顺序无效"})
				return
			}
			seen[id] = true
		}
	}
	if r.Method == http.MethodPut && page == "overview" {
		respond(w, http.StatusBadRequest, map[string]string{"message": "工作台概览无需收藏"})
		return
	}
	if r.Method != http.MethodGet && order == nil && !favoritePageID.MatchString(page) {
		respond(w, http.StatusBadRequest, map[string]string{"message": "标签页标识无效"})
		return
	}
	ids, err := updateFavorites(r, filepath.Join(s.Config.Server.DataDir, "user-preferences.sqlite"), login.Username, page, order)
	if err != nil {
		log.Printf("收藏夹操作失败 (%T): %v", err, err)
		respond(w, http.StatusServiceUnavailable, map[string]string{"message": "收藏夹暂时无法读取或保存，请稍后重试"})
		return
	}
	if r.Method == http.MethodGet {
		respond(w, http.StatusOK, ids)
		return
	}
	if order != nil {
		respond(w, http.StatusOK, map[string]bool{"saved": true})
		return
	}
	respond(w, http.StatusOK, map[string]bool{"favorite": r.Method == http.MethodPut})
}

func updateFavorites(r *http.Request, path, username, page string, order []string) ([]string, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	ctx := r.Context()
	if _, err = db.ExecContext(ctx, `PRAGMA busy_timeout = 5000`); err != nil {
		return nil, err
	}
	if _, err = db.ExecContext(ctx, `PRAGMA foreign_keys = ON`); err != nil {
		return nil, err
	}
	if _, err = db.ExecContext(ctx, `
CREATE TABLE IF NOT EXISTS page_favorites (
	username TEXT NOT NULL,
	page_id  TEXT NOT NULL,
	PRIMARY KEY (username, page_id)
);
CREATE TABLE IF NOT EXISTS page_favorite_order (
	username TEXT NOT NULL,
	page_id  TEXT NOT NULL,
	position INTEGER NOT NULL,
	PRIMARY KEY (username, page_id),
	FOREIGN KEY (username, page_id) REFERENCES page_favorites (username, page_id) ON DELETE CASCADE
)`); err != nil {
		return nil, err
	}
	if order != nil {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return nil, err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `DELETE FROM page_favorite_order WHERE username = ?`, username); err != nil {
			return nil, err
		}
		for position, id := range order {
			if _, err := tx.ExecContext(ctx, `
INSERT INTO page_favorite_order (username, page_id, position)
SELECT username, page_id, ? FROM page_favorites WHERE username = ? AND page_id = ?`, position, username, id); err != nil {
				return nil, err
			}
		}
		return nil, tx.Commit()
	}
	switch r.Method {
	case http.MethodPut:
		_, err = db.ExecContext(ctx, `INSERT INTO page_favorites (username, page_id) VALUES (?, ?) ON CONFLICT DO NOTHING`, username, page)
		return nil, err
	case http.MethodDelete:
		_, err = db.ExecContext(ctx, `DELETE FROM page_favorites WHERE username = ? AND page_id = ?`, username, page)
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `
SELECT f.page_id
FROM page_favorites AS f
LEFT JOIN page_favorite_order AS o ON o.username = f.username AND o.page_id = f.page_id
WHERE f.username = ? AND f.page_id <> 'overview'
ORDER BY o.position IS NULL, o.position, f.rowid`, username)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []string{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
