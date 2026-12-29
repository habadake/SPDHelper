package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendNotification(t *testing.T) {
	const title, body = "库存监控", "第一行\n第二行 & +"
	const iconURL = "https://spd.example/helper/favicon.png?version=1"
	for _, tc := range []struct {
		name, reply, wantError string
		level                  notificationLevel
		status                 int
	}{
		{name: "accepted", level: notificationTimeSensitive, status: http.StatusOK, reply: `{"code":200}`},
		{name: "default level", status: http.StatusOK, reply: `{"code":200}`},
		{name: "redirect", level: notificationActive, status: http.StatusTemporaryRedirect, wantError: "HTTP 307"},
		{name: "HTTP error", level: notificationCritical, status: http.StatusTooManyRequests, wantError: "HTTP 429"},
		{name: "Bark error", level: notificationPassive, status: http.StatusOK, reply: `{"code":400,"message":"device-key"}`, wantError: "400"},
		{name: "unexpected reply", status: http.StatusOK, reply: `<html>device-key</html>`, wantError: "响应无效"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/bark/device-key" || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				var message map[string]string
				if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
					t.Errorf("decode notification: %v", err)
				}
				level := tc.level
				if level == "" {
					level = notificationActive
				}
				if message["title"] != title || message["body"] != body || message["level"] != string(level) ||
					message["group"] != "SPD" || message["icon"] != iconURL {
					t.Errorf("unexpected notification: %v", message)
				}
				if tc.status == http.StatusTemporaryRedirect {
					w.Header().Set("Location", "/unexpected")
				}
				w.WriteHeader(tc.status)
				_, _ = fmt.Fprint(w, tc.reply)
			}))
			defer upstream.Close()
			s := &Server{}
			s.Config.BarkURL = upstream.URL + "/bark/device-key"
			s.Config.BarkIconURL = iconURL
			err := s.sendNotification(context.Background(), title, body, tc.level)
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantError) || strings.Contains(err.Error(), "device-key") {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestSendNotificationDisabled(t *testing.T) {
	s := &Server{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.sendNotification(ctx, "标题", "内容", notificationActive); err != nil {
		t.Fatal(err)
	}
}
