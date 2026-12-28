package server

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"nimaime/spdhelper/internal/config"
)

type configEditor struct {
	path           string
	requireSession func(http.ResponseWriter, *http.Request) bool
	save           func(context.Context, config.Config, func() error) (reloadResult, error)
	mu             sync.Mutex
}

func (e *configEditor) serve(w http.ResponseWriter, r *http.Request) {
	if e.path == "" {
		respond(w, 404, map[string]string{"message": "未指定可编辑的配置文件"})
		return
	}
	remote, _, _ := net.SplitHostPort(r.RemoteAddr)
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	if !net.ParseIP(remote).IsLoopback() || !(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()) {
		respond(w, 403, map[string]string{"message": "请在部署机器上通过 localhost 或本机回环地址打开 SPD Helper 后编辑配置"})
		return
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" {
		respond(w, 403, map[string]string{"message": "请从 SPD Helper 页面打开配置编辑器"})
		return
	}
	if !e.requireSession(w, r) {
		return
	}
	if r.Method != http.MethodPut {
		content, err := os.ReadFile(e.path)
		if err != nil {
			respond(w, 500, map[string]string{"message": "无法读取配置文件"})
			return
		}
		respond(w, 200, map[string]string{
			"content":  string(content),
			"revision": configRevision(content),
		})
		return
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		respond(w, 415, map[string]string{"message": "配置文件必须使用 JSON 格式"})
		return
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		respond(w, 400, map[string]string{"message": "无法读取提交的配置，文件大小上限为 1 MiB"})
		return
	}
	if hasLegacyTasks(content) {
		respond(w, 400, map[string]string{"message": "请移除旧定时配置，改在系统工具的定时任务页设置"})
		return
	}
	next, err := config.Parse(e.path, content)
	if err != nil {
		respond(w, 400, map[string]string{"message": err.Error()})
		return
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	current, err := os.ReadFile(e.path)
	if err != nil {
		respond(w, 500, map[string]string{"message": "无法读取配置文件"})
		return
	}
	if r.Header.Get("If-Match") != configRevision(current) {
		respond(w, 409, map[string]string{"message": "配置文件已被修改，请保留本次编辑内容，关闭后重新打开，再合并修改"})
		return
	}
	result, err := e.save(r.Context(), next, func() error {
		path, err := filepath.EvalSymlinks(e.path)
		if err == nil {
			err = replaceConfigFile(path, content)
		}
		if err != nil {
			return fmt.Errorf("保存配置文件失败，请检查文件和目录权限")
		}
		return nil
	})
	if err != nil {
		respond(w, 422, map[string]string{"message": err.Error()})
		return
	}
	result.Revision = configRevision(content)
	respond(w, 200, result)
}

func configRevision(content []byte) string {
	return fmt.Sprintf(`"%x"`, sha256.Sum256(content))
}

func replaceConfigFile(path string, content []byte) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".spdhelper-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(content)
	if err := file.Close(); err != nil {
		return err
	}
	if writeErr != nil {
		return writeErr
	}
	return os.Rename(file.Name(), path)
}
