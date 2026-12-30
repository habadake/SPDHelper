//go:build !windows && !linux

package autostart

import (
	"context"
	"fmt"
)

func configKey(path string) string { return path }

func (installation) manage(_ context.Context, action string) (Status, error) {
	if action != "status" {
		return Status{}, fmt.Errorf("当前平台未提供开机自启动")
	}
	return Status{}, nil
}
