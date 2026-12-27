package server

import (
	"encoding/json"
	"net/http"
	"time"
)

func (s *Server) versionInfo(w http.ResponseWriter, r *http.Request) {
	respond(w, 200, s.Updater.Info())
}

func (s *Server) checkUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireInformationOfficer(w, r) {
		return
	}
	status, err := s.Updater.Check(r.Context())
	if err != nil {
		respond(w, 502, map[string]string{"message": err.Error()})
		return
	}
	respond(w, 200, status)
}

func (s *Server) installUpdate(w http.ResponseWriter, r *http.Request) {
	if !s.requireInformationOfficer(w, r) {
		return
	}
	var input struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&input); err != nil || input.Version == "" {
		respond(w, 400, map[string]string{"message": "更新版本无效"})
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Minute))
	if err := s.Updater.Install(r.Context(), input.Version); err != nil {
		respond(w, 409, map[string]string{"message": err.Error()})
		return
	}
	respond(w, 202, map[string]string{"message": "安装包已校验，服务即将重启"})
	_ = http.NewResponseController(w).Flush()
	s.Updater.Stop()
}
