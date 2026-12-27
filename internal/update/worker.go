package update

import (
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"nimaime/spdhelper/internal/version"
)

const workerFlag = "--internal-update-worker"
const readyEnv = "SPDHELPER_UPDATE_READY"
const expectedEnv = "SPDHELPER_UPDATE_VERSION"

func launchWorker(exe, dir, candidate, expected string) (*os.File, error) {
	helper := filepath.Join(dir, "updater"+filepath.Ext(exe))
	source, err := os.Open(exe)
	if err != nil {
		return nil, err
	}
	defer source.Close()
	dest, err := os.OpenFile(helper, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return nil, err
	}
	_, err = io.Copy(dest, source)
	closeErr := dest.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		return nil, closeErr
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	logFile, err := os.OpenFile(filepath.Join(dir, "update.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		writer.Close()
		return nil, err
	}
	defer logFile.Close()
	args := append([]string{workerFlag, exe, candidate, expected}, os.Args[1:]...)
	cmd := exec.Command(helper, args...)
	cmd.Stdin = reader
	cmd.Stdout, cmd.Stderr = logFile, logFile
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		writer.Close()
		return nil, err
	}
	_ = cmd.Process.Release()
	return writer, nil
}

// RunWorker runs in a separate copy of the original executable, so Windows can
// release the original image before the replacement is installed.
func RunWorker() bool {
	if len(os.Args) < 5 || os.Args[1] != workerFlag {
		return false
	}
	if err := replaceAndRestart(os.Args[2], os.Args[3], os.Args[4], os.Args[5:]); err != nil {
		log.Printf("更新失败: %v", err)
	}
	return true
}

func replaceAndRestart(exe, candidate, expected string, args []string) error {
	// The original holds the pipe open until process exit.
	if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
		return err
	}
	dir := filepath.Dir(candidate)
	backup := filepath.Join(dir, "previous"+filepath.Ext(exe))
	ready := filepath.Join(dir, "ready")
	if err := renameRetry(exe, backup); err != nil {
		_ = restartOriginal(exe, args)
		return err
	}
	if err := os.Rename(candidate, exe); err != nil {
		return rollback(exe, backup, args, err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.Env = append(os.Environ(), readyEnv+"="+ready, expectedEnv+"="+expected)
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return rollback(exe, backup, args, err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case err := <-done:
			return rollback(exe, backup, args, fmt.Errorf("新程序启动失败: %v", err))
		case <-ticker.C:
			if b, err := os.ReadFile(ready); err == nil && string(b) == expected {
				log.Printf("已更新至 %s", expected)
				_ = os.Remove(ready)
				return nil
			}
		case <-deadline.C:
			_ = cmd.Process.Kill()
			<-done
			return rollback(exe, backup, args, fmt.Errorf("新程序启动超时"))
		}
	}
}

func renameRetry(from, to string) error {
	var err error
	for i := 0; i < 50; i++ {
		err = os.Rename(from, to)
		if err == nil {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

func rollback(exe, backup string, args []string, cause error) error {
	if err := os.Remove(exe); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("%v; 删除失败程序: %w", cause, err)
	}
	if err := renameRetry(backup, exe); err != nil {
		return fmt.Errorf("%v; 恢复旧程序: %w", cause, err)
	}
	if err := restartOriginal(exe, args); err != nil {
		return fmt.Errorf("%v; 重启旧程序: %w", cause, err)
	}
	return cause
}

func restartOriginal(exe string, args []string) error {
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	hideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// MarkReady is called only after the new process has bound its HTTP listener.
func MarkReady() error {
	path, expected := os.Getenv(readyEnv), os.Getenv(expectedEnv)
	if path == "" {
		return nil
	}
	_ = os.Unsetenv(readyEnv)
	_ = os.Unsetenv(expectedEnv)
	if expected != "V"+version.Current {
		return fmt.Errorf("新程序版本与 Release 标签不一致: %s", version.Current)
	}
	if !strings.HasPrefix(filepath.Base(filepath.Dir(path)), ".spdhelper-update-") {
		return fmt.Errorf("更新目录无效")
	}
	return os.WriteFile(path, []byte(expected), 0600)
}
