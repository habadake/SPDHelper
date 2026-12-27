package server

import (
	"net/http"
	"sync/atomic"
)

type reportProgress struct {
	total     int
	completed atomic.Int64
	cleanup   func()
}

func (p *reportProgress) update(n int) { p.completed.Store(int64(n)) }
func (p *reportProgress) close() {
	if p.cleanup != nil {
		p.cleanup()
	}
}
func (s *Server) startReportProgress(r *http.Request, session string, total int) *reportProgress {
	p := &reportProgress{total: total}
	id := r.Header.Get("X-Report-Progress")
	if tableIDPattern.MatchString(id) {
		key := session + ":" + id
		s.reportProgress.Store(key, p)
		p.cleanup = func() { s.reportProgress.CompareAndDelete(key, p) }
	}
	return p
}
func (s *Server) reportExportProgress(w http.ResponseWriter, r *http.Request) {
	// The export already validated upstream authorization. Poll only its session-owned progress.
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		detailFail(w, 401, "请先登录")
		return
	}
	if _, err = s.Store.Get(cookie.Value); err != nil {
		detailFail(w, 401, "登录已过期，请重新登录")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	v, ok := s.reportProgress.Load(cookie.Value + ":" + r.PathValue("id"))
	if !ok {
		respond(w, 200, map[string]int{"total": 0, "completed": 0})
		return
	}
	p := v.(*reportProgress)
	respond(w, 200, map[string]any{"total": p.total, "completed": p.completed.Load()})
}
