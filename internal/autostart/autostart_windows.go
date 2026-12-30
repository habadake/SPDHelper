package autostart

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

func configKey(path string) string { return strings.ToLower(path) }

// Pass paths as data, keeping them out of the PowerShell program text.
func (app installation) manage(ctx context.Context, action string) (Status, error) {
	status := Status{Supported: true, Method: "Windows 计划任务"}
	if action == "enable" && strings.Contains(app.executable+app.config+app.directory, "%") {
		return status, fmt.Errorf("计划任务会展开路径中的环境变量，请使用不含 %% 的部署路径")
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return status, err
	}
	powershell := filepath.Join(system, "WindowsPowerShell", "v1.0", "powershell.exe")
	code := utf16.Encode([]rune(taskScript))
	encoded := make([]byte, 2*len(code))
	for i, unit := range code {
		binary.LittleEndian.PutUint16(encoded[2*i:], unit)
	}
	cmd := exec.CommandContext(ctx, powershell, "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(encoded))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(),
		"SPDHELPER_TASK_NAME="+app.id,
		"SPDHELPER_TASK_ACTION="+action,
		"SPDHELPER_TASK_EXE="+app.executable,
		"SPDHELPER_TASK_CONFIG="+syscall.EscapeArg("-config="+app.config),
		"SPDHELPER_TASK_DIRECTORY="+app.directory)
	out, err := cmd.Output()
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && len(exit.Stderr) > 0 {
			err = fmt.Errorf("%s (%w)", strings.TrimSpace(string(exit.Stderr)), err)
		}
		return status, fmt.Errorf("无法操作 Windows 计划任务，请使用部署账号以管理员身份运行命令行的 -autostart（%w）", err)
	}
	switch strings.TrimSpace(string(out)) {
	case "enabled":
		status.Enabled = true
	case "disabled":
	default:
		return status, fmt.Errorf("无法读取 Windows 计划任务状态")
	}
	return status, nil
}

const taskScript = `
$ErrorActionPreference = 'Stop'
[Console]::OutputEncoding = [Text.UTF8Encoding]::new($false)
trap { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }
$service = New-Object -ComObject 'Schedule.Service'
$service.Connect()
$folder = $service.GetFolder('\')
$name = $env:SPDHELPER_TASK_NAME

if ($env:SPDHELPER_TASK_ACTION -eq 'enable') {
    $identity = [Security.Principal.WindowsIdentity]::GetCurrent()
    $sid = $identity.User.Value
    $definition = $service.NewTask(0)
    $definition.RegistrationInfo.Description = 'Start SPD Helper when Windows boots.'
    $definition.Principal.UserId = $sid
    $definition.Principal.LogonType = 2 # S4U
    $definition.Settings.ExecutionTimeLimit = 'PT0S'
    $definition.Settings.DisallowStartIfOnBatteries = $false
    $definition.Settings.StopIfGoingOnBatteries = $false
    $definition.Settings.MultipleInstances = 2 # IgnoreNew
    $null = $definition.Triggers.Create(8) # Boot
    $launch = $definition.Actions.Create(0)
    $launch.Path = $env:SPDHELPER_TASK_EXE
    $launch.Arguments = $env:SPDHELPER_TASK_CONFIG
    $launch.WorkingDirectory = $env:SPDHELPER_TASK_DIRECTORY
    $task = $folder.RegisterTaskDefinition($name, $definition, 6, $sid, $null, 2, $null)
} else {
    try {
        $task = $folder.GetTask($name)
    } catch {
        $exception = $_.Exception
        while ($exception -and $exception.HResult -ne -2147024894) {
            $exception = $exception.InnerException
        }
        if (!$exception) { throw }
    }
    if ($task -and $env:SPDHELPER_TASK_ACTION -eq 'disable' -and $task.Enabled) {
        $task.Enabled = $false
    }
}
if ($task -and $task.Enabled) { 'enabled' } else { 'disabled' }
`
