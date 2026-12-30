package server

import (
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"

	"nimaime/spdhelper/internal/autostart"
)

func (s *Server) autostartSettings(configPath string) http.HandlerFunc {
	var mu sync.Mutex
	return func(w http.ResponseWriter, r *http.Request) {
		if !localSettingsRequest(r) {
			respond(w, 403, map[string]string{"message": "请在部署机器上通过 localhost 或本机回环地址管理开机自启动"})
			return
		}
		if !s.requireInformationOfficer(w, r) {
			return
		}
		if configPath == "" {
			respond(w, 404, map[string]string{"message": "未指定配置文件"})
			return
		}
		action := "status"
		if r.Method == http.MethodPut {
			var input struct {
				Enabled *bool `json:"enabled"`
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&input) != nil || decoder.Decode(new(any)) != io.EOF || input.Enabled == nil {
				respond(w, 400, map[string]string{"message": "开机自启动设置格式无效"})
				return
			}
			action = "disable"
			if *input.Enabled {
				action = "enable"
			}
		}
		mu.Lock()
		status, err := autostart.Manage(r.Context(), configPath, action)
		mu.Unlock()
		if err != nil {
			log.Printf("开机自启动 %s 失败：%v", action, err)
			respond(w, 422, map[string]string{"message": err.Error()})
			return
		}
		respond(w, 200, status)
	}
}

func localSettingsRequest(r *http.Request) bool {
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	return net.ParseIP(remote).IsLoopback() &&
		(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) &&
		sameOriginSettingsRequest(r)
}
