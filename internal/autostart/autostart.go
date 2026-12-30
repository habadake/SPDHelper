package autostart

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type Status struct {
	Supported bool   `json:"supported"`
	Enabled   bool   `json:"enabled"`
	Method    string `json:"method"`
}

type installation struct {
	id         string
	executable string
	config     string
	directory  string
}

// Manage queries or changes the operating system registration for this configuration.
func Manage(ctx context.Context, configPath, action string) (Status, error) {
	if action != "status" && action != "enable" && action != "disable" {
		return Status{}, fmt.Errorf("开机自启动操作须为 status、enable 或 disable")
	}
	if configPath == "" {
		return Status{}, fmt.Errorf("未指定配置文件")
	}
	path, err := filepath.Abs(configPath)
	if err != nil {
		return Status{}, err
	}
	app := installation{config: path}
	key := sha256.Sum256([]byte(configKey(path)))
	app.id = fmt.Sprintf("spdhelper-%x", key[:12])
	if action == "enable" {
		info, err := os.Stat(path)
		if err != nil {
			return Status{}, fmt.Errorf("无法读取启动配置: %w", err)
		}
		if !info.Mode().IsRegular() {
			return Status{}, fmt.Errorf("启动配置须为普通文件")
		}
		app.executable, err = os.Executable()
		if err != nil {
			return Status{}, err
		}
		if strings.HasPrefix(strings.ToLower(filepath.Base(app.executable)), "__debug_bin") ||
			strings.Contains(strings.ToLower(app.executable), "go-build") {
			return Status{}, fmt.Errorf("请使用固定路径下的编译版程序设置开机自启动")
		}
		app.directory, err = os.Getwd()
		if err != nil {
			return Status{}, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	return app.manage(ctx, action)
}
