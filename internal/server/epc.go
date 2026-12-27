package server

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
)

var epcPattern = regexp.MustCompile(`^E[0-9]{15}$`)

func cleanEPC(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	if epcPattern.MatchString(value) {
		return value
	}
	return ""
}

func (s *Server) epcTrace(w http.ResponseWriter, r *http.Request) {
	epc := cleanEPC(r.URL.Query().Get("epc"))
	if epc == "" {
		respond(w, 400, map[string]string{"message": "EPC 格式不正确"})
		return
	}
	if !s.requireSession(w, r) {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	result, err := s.queryEPC(r.Context(), login, epc)
	if err != nil {
		s.upstreamError(w, err)
		return
	}
	_ = s.Store.Update(cookie.Value, login)
	respond(w, 200, result)
}

func (s *Server) epcDB(ctx context.Context) (*sql.DB, error) {
	db, err := sql.Open("sqlite", filepath.Join(s.Config.Server.DataDir, "epc-mobile.sqlite"))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err == nil {
		_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS epc_mobile (
			username TEXT PRIMARY KEY, token TEXT NOT NULL UNIQUE, pending TEXT NOT NULL DEFAULT '[]'
		)`)
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

func epcStorageError(w http.ResponseWriter) {
	respond(w, 503, map[string]string{"message": "扫码配置或接收队列暂时不可用，请稍后重试"})
}

func (s *Server) epcPair(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	cookie, _ := r.Cookie(cookieName)
	login, err := s.Store.Get(cookie.Value)
	if err != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	var input struct {
		Rotate bool `json:"rotate"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input) != nil {
		respond(w, 400, map[string]string{"message": "请求格式错误"})
		return
	}
	s.epcMu.Lock()
	defer s.epcMu.Unlock()
	ctx := r.Context()
	db, err := s.epcDB(ctx)
	if err != nil {
		epcStorageError(w)
		return
	}
	defer db.Close()
	var token string
	err = db.QueryRowContext(ctx, "SELECT token FROM epc_mobile WHERE username=?", login.Username).Scan(&token)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		epcStorageError(w)
		return
	}
	if errors.Is(err, sql.ErrNoRows) || input.Rotate {
		var secret [32]byte
		if _, err = rand.Read(secret[:]); err != nil {
			epcStorageError(w)
			return
		}
		token = hex.EncodeToString(secret[:])
		_, err = db.ExecContext(ctx, `INSERT INTO epc_mobile(username,token) VALUES(?,?)
			ON CONFLICT(username) DO UPDATE SET token=excluded.token`, login.Username, token)
		if err != nil {
			epcStorageError(w)
			return
		}
	}
	respond(w, 200, map[string]string{"token": token})
}

func (s *Server) epcScan(w http.ResponseWriter, r *http.Request) {
	var username, token string
	submitted := make([]string, 0)
	if r.Method == http.MethodGet {
		cookie, err := r.Cookie(cookieName)
		if err != nil {
			respond(w, 401, map[string]string{"message": "请先登录"})
			return
		}
		login, err := s.Store.Get(cookie.Value)
		if err != nil {
			respond(w, 401, map[string]string{"message": "登录已失效"})
			return
		}
		username = login.Username
	} else {
		var found bool
		token, found = strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !found || len(token) != 64 {
			respond(w, 401, map[string]string{"message": "扫码接收凭证无效"})
			return
		}
		var input struct {
			EPC  string   `json:"epc"`
			EPCs []string `json:"epcs"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&input) != nil {
			respond(w, 400, map[string]string{"message": "请求格式错误"})
			return
		}
		seen := make(map[string]bool)
		for _, raw := range append(input.EPCs, input.EPC) {
			if code := cleanEPC(raw); code != "" && !seen[code] {
				seen[code] = true
				submitted = append(submitted, code)
			}
		}
	}
	owner, codes, status := s.epcScanQueue(r.Context(), username, token, submitted)
	switch status {
	case 401:
		respond(w, status, map[string]string{"message": "扫码接收凭证无效"})
		return
	case 429:
		respond(w, status, map[string]string{"message": "接收队列已满"})
		return
	case 200:
	default:
		epcStorageError(w)
		return
	}
	if r.Method == http.MethodGet {
		respond(w, 200, map[string]any{"epcs": codes})
		return
	}
	result := map[string]any{"accepted": len(codes), "epcs": codes}
	// Query even when this EPC was already queued, so repeated scans can refresh the phone.
	if len(submitted) == 1 {
		result["trace"] = s.mobileEPCTrace(r.Context(), owner, submitted[0])
	}
	respond(w, 200, result)
}

// Keep database operations serialized without holding the lock during the SPD request.
func (s *Server) epcScanQueue(ctx context.Context, username, token string, submitted []string) (string, []string, int) {
	s.epcMu.Lock()
	defer s.epcMu.Unlock()
	db, err := s.epcDB(ctx)
	if err != nil {
		return "", nil, 503
	}
	defer db.Close()
	var pending string
	if token == "" {
		err = db.QueryRowContext(ctx, "SELECT pending FROM epc_mobile WHERE username=?", username).Scan(&pending)
		if errors.Is(err, sql.ErrNoRows) {
			return username, []string{}, 200
		}
	} else {
		err = db.QueryRowContext(ctx, "SELECT username,pending FROM epc_mobile WHERE token=?", token).Scan(&username, &pending)
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, 401
		}
	}
	queue := make([]string, 0)
	if err != nil || json.Unmarshal([]byte(pending), &queue) != nil {
		return "", nil, 503
	}
	if token == "" {
		if len(queue) > 0 {
			if _, err = db.ExecContext(ctx, "UPDATE epc_mobile SET pending='[]' WHERE username=?", username); err != nil {
				return "", nil, 503
			}
		}
		return username, queue, 200
	}
	queued := make(map[string]bool)
	for _, code := range queue {
		queued[code] = true
	}
	accepted := make([]string, 0)
	for _, code := range submitted {
		if !queued[code] {
			accepted = append(accepted, code)
		}
	}
	if len(queue)+len(accepted) > 5000 {
		return "", nil, 429
	}
	if len(accepted) > 0 {
		raw, _ := json.Marshal(append(queue, accepted...))
		if _, err = db.ExecContext(ctx, "UPDATE epc_mobile SET pending=? WHERE username=?", string(raw), username); err != nil {
			return "", nil, 503
		}
	}
	return username, accepted, 200
}
