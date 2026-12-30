package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"nimaime/spdhelper/internal/config"
)

//go:embed config.example.json web/config-form.js web/style.css web/favicon.png web/setup.html web/setup.js
var setupAssets embed.FS

type setupResult struct {
	config   config.Config
	listener net.Listener
}

func validateSetupConfig(c config.Config) error {
	if strings.TrimSpace(c.Database.Username) == "" {
		return errors.New("请填写 MySQL 只读数据库用户名")
	}
	return nil
}

func runSetup(ctx context.Context, path string, problem error, browse func(string) error) (config.Config, net.Listener, error) {
	original, err := os.ReadFile(path)
	missing := errors.Is(err, os.ErrNotExist)
	if err != nil && !missing {
		return config.Config{}, nil, err
	}
	// Another process may have completed setup since the first read.
	if c, err := config.Parse(path, original); err == nil && validateSetupConfig(c) == nil {
		return c, nil, nil
	}

	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return config.Config{}, nil, err
	}
	defer listener.Close()
	host := listener.Addr().String()
	origin := "http://" + host
	prefix := "/" + rand.Text() + "/"
	initial := setupDraft(original)
	message := problem.Error()
	if missing {
		message = "请填写 SPD 原站及 MySQL 只读数据库信息，然后保存配置。"
	}
	saved := make(chan setupResult, 1)
	var saveMu sync.Mutex
	var completed bool

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		if r.Host != host || !strings.HasPrefix(r.URL.Path, prefix) {
			http.NotFound(w, r)
			return
		}
		target := strings.TrimPrefix(r.URL.Path, prefix)
		switch {
		case r.Method == http.MethodGet && target == "config":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"content": initial, "message": message})
		case r.Method == http.MethodPost && target == "config":
			mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if r.Header.Get("Origin") != origin || mediaType != "application/json" {
				http.Error(w, "请求来源或格式无效", http.StatusForbidden)
				return
			}
			content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				http.Error(w, "无法读取配置，文件大小上限为 1 MiB", http.StatusBadRequest)
				return
			}
			saveMu.Lock()
			defer saveMu.Unlock()
			if completed {
				http.Error(w, "配置已保存，请打开工作台", http.StatusConflict)
				return
			}
			result, err := saveStartupConfig(path, original, missing, content)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			completed = true
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"url": browserURL(result.listener.Addr())})
			saved <- result
		case r.Method == http.MethodGet:
			assets := map[string]string{
				"setup.html": "setup.html", "setup.js": "setup.js", "config-form.js": "config-form.js",
				"style.css": "style.css", "favicon.png": "favicon.png",
			}
			if name, ok := assets[target]; ok {
				http.ServeFileFS(w, r, setupAssets, "web/"+name)
				return
			}
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	})

	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second}
	failures := make(chan error, 1)
	go func() { failures <- srv.Serve(listener) }()
	address := origin + prefix + "setup.html"
	log.Printf("首次配置页面 %s", address)
	if err := browse(address); err != nil {
		log.Printf("无法打开默认浏览器: %v", err)
	}
	select {
	case <-ctx.Done():
		_ = srv.Close()
		return config.Config{}, nil, ctx.Err()
	case err := <-failures:
		_ = srv.Close()
		return config.Config{}, nil, err
	case result := <-saved:
		// Drain the browser's response without delaying the workbench listener.
		go func() {
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if err := srv.Shutdown(shutdown); err != nil {
				_ = srv.Close()
			}
		}()
		return result.config, result.listener, nil
	}
}

func saveStartupConfig(path string, original []byte, missing bool, content []byte) (setupResult, error) {
	c, err := config.Parse(path, content)
	if err != nil {
		return setupResult{}, err
	}
	if err := validateSetupConfig(c); err != nil {
		return setupResult{}, err
	}
	current, err := os.ReadFile(path)
	if (missing && !errors.Is(err, os.ErrNotExist)) ||
		(!missing && (err != nil || !bytes.Equal(current, original))) {
		return setupResult{}, errors.New("配置文件在填写期间已被修改，请重新启动 SPD Helper 后再编辑")
	}
	if !missing {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return setupResult{}, errors.New("无法访问现有配置文件")
		}
	}
	listener, err := net.Listen("tcp", c.Server.Listen)
	if err != nil {
		return setupResult{}, fmt.Errorf("无法监听 %s，请检查地址和端口是否可用", c.Server.Listen)
	}
	if err := config.ReplaceFile(path, content); err != nil {
		_ = listener.Close()
		return setupResult{}, errors.New("保存配置文件失败，请检查文件和目录权限")
	}
	return setupResult{config: c, listener: listener}, nil
}

func setupDraft(original []byte) string {
	template, _ := setupAssets.ReadFile("config.example.json")
	var defaults map[string]any
	_ = json.Unmarshal(template, &defaults)
	defaults["spd"].(map[string]any)["base_url"] = ""
	defaults["database"].(map[string]any)["host"] = ""
	var values map[string]any
	if len(bytes.TrimSpace(original)) != 0 {
		decoder := json.NewDecoder(bytes.NewReader(original))
		decoder.UseNumber()
		if !json.Valid(original) || decoder.Decode(&values) != nil {
			return string(original)
		}
	}
	for key, value := range values {
		fields, isGroup := value.(map[string]any)
		group, hasDefaults := defaults[key].(map[string]any)
		if isGroup && hasDefaults {
			for name, field := range fields {
				group[name] = field
			}
		} else {
			defaults[key] = value
		}
	}
	content, _ := json.MarshalIndent(defaults, "", "  ")
	return string(content) + "\n"
}
