package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type notificationLevel string

const (
	notificationPassive       notificationLevel = "passive"
	notificationActive        notificationLevel = "active"
	notificationTimeSensitive notificationLevel = "timeSensitive"
	notificationCritical      notificationLevel = "critical"
)

func (level notificationLevel) valid() bool {
	switch level {
	case notificationPassive, notificationActive, notificationTimeSensitive, notificationCritical:
		return true
	}
	return false
}

var barkClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

// sendNotification uses the current configuration and skips delivery when Bark is disabled.
// Callers hold configMu for reading, as they do when running scheduled tasks.
func (s *Server) sendNotification(ctx context.Context, title, body string, level notificationLevel) error {
	if s.Config.BarkURL == "" {
		return nil
	}
	if level == "" {
		level = notificationActive
	}
	if !level.valid() {
		return fmt.Errorf("无效的 Bark 通知级别")
	}

	message := struct {
		Title string            `json:"title"`
		Body  string            `json:"body"`
		Level notificationLevel `json:"level"`
		Group string            `json:"group"`
		Icon  string            `json:"icon"`
	}{Title: title, Body: body, Level: level, Group: "SPD", Icon: s.Config.BarkIconURL}
	payload, err := json.Marshal(message)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Config.BarkURL, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("无法构造 Bark 推送请求")
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	resp, err := barkClient.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// HTTP errors may contain the device key from the request URL.
		return fmt.Errorf("Bark 推送请求失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Bark 推送失败（HTTP %d）", resp.StatusCode)
	}
	var result struct {
		Code int `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return fmt.Errorf("Bark 推送响应无效")
	}
	if result.Code != http.StatusOK {
		return fmt.Errorf("Bark 推送失败（业务状态码 %d）", result.Code)
	}
	return nil
}
