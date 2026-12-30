package autostart

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

func configKey(path string) string { return path }

func (app installation) manage(ctx context.Context, action string) (Status, error) {
	status := Status{Supported: true, Method: "Linux systemd 用户服务"}
	unit := app.id + ".service"
	uid := strconv.Itoa(os.Getuid())
	switch action {
	case "enable":
		version, err := runSystemd(ctx, "systemctl", "--user", "show", "--property=Version", "--value")
		if err != nil {
			return status, err
		}
		major := version
		if i := strings.IndexFunc(major, func(r rune) bool { return r < '0' || r > '9' }); i >= 0 {
			major = major[:i]
		}
		if number, _ := strconv.Atoi(major); number < 250 {
			return status, fmt.Errorf("开机自启动需要 systemd 250 或更新版本")
		}
		content, err := app.unitContent()
		if err != nil {
			return status, err
		}
		configDir, err := os.UserConfigDir()
		if err != nil {
			return status, err
		}
		dir := filepath.Join(configDir, "systemd", "user")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return status, err
		}
		linger, _ := runSystemd(ctx, "loginctl", "show-user", "--property=Linger", "--value", uid)
		if linger != "yes" {
			if _, err := runSystemd(ctx, "loginctl", "--no-ask-password", "enable-linger", uid); err != nil {
				return status, fmt.Errorf("无法启用开机用户服务，请让系统管理员执行 loginctl enable-linger %s: %w", uid, err)
			}
		}
		if err := writeUnit(filepath.Join(dir, unit), content); err != nil {
			return status, err
		}
		if _, err := runSystemd(ctx, "systemctl", "--user", "--no-ask-password", "enable", unit); err != nil {
			return status, err
		}
	case "disable":
		enabled, err := unitEnabled(ctx, unit)
		if err != nil || !enabled {
			return status, err
		}
		if _, err := runSystemd(ctx, "systemctl", "--user", "--no-ask-password", "disable", unit); err != nil {
			return status, err
		}
	}
	enabled, err := unitEnabled(ctx, unit)
	if err != nil || !enabled {
		return status, err
	}
	linger, err := runSystemd(ctx, "loginctl", "show-user", "--property=Linger", "--value", uid)
	status.Enabled = err == nil && linger == "yes"
	return status, err
}

func unitEnabled(ctx context.Context, name string) (bool, error) {
	state, err := runSystemd(ctx, "systemctl", "--user", "is-enabled", name)
	switch state {
	case "enabled":
		return true, nil
	case "disabled", "not-found", "enabled-runtime":
		return false, nil
	}
	if err == nil {
		err = fmt.Errorf("无法识别 systemd 自启动状态 %q", state)
	}
	return false, err
}

func runSystemd(ctx context.Context, program string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	output, err := cmd.Output()
	if exit, ok := err.(*exec.ExitError); ok {
		err = fmt.Errorf("%s: %s (%w)", program, strings.TrimSpace(string(exit.Stderr)), err)
	}
	return strings.TrimSpace(string(output)), err
}

func (app installation) unitContent() (string, error) {
	for _, path := range []string{app.executable, app.config, app.directory} {
		if strings.ContainsFunc(path, unicode.IsControl) {
			return "", fmt.Errorf("systemd 启动路径不能含有控制字符")
		}
	}
	escape := strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "%", "%%")
	exe := "\"" + escape.Replace(app.executable) + "\""
	config := "\"-config=" + escape.Replace(app.config) + "\""
	directory := strings.ReplaceAll(strings.TrimRight(app.directory, "/")+"/", "%", "%%")
	// Keep the unit active during the updater's handoff to the replacement process.
	return "[Unit]\nDescription=SPD Helper\n\n[Service]\nType=exec\nExitType=cgroup\n" +
		"WorkingDirectory=" + directory + "\n" +
		"ExecStart=:" + exe + " " + config + "\n\n[Install]\nWantedBy=default.target\n", nil
}

func writeUnit(path, content string) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".spdhelper-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.WriteString(content)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}
