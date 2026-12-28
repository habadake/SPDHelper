package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/update"
	"nimaime/spdhelper/internal/version"
)

func main() {
	if update.RunWorker() {
		return
	}
	showVersion := flag.Bool("version", false, "显示版本号")
	path := flag.String("config", "config.json", "配置文件路径")
	flag.Parse()
	if *showVersion {
		fmt.Println("V" + version.Current)
		return
	}
	configPath, e := filepath.Abs(*path)
	if e != nil {
		log.Fatalf("无法解析配置文件路径: %v", e)
	}
	c, e := config.Load(configPath)
	if e != nil {
		log.Fatalf("读取配置失败: %v", e)
	}
	store, e := session.New(c.Server.DataDir)
	if e != nil {
		log.Fatalf("初始化会话失败: %v", e)
	}
	store.Prune()
	materialService, e := materials.Open(c)
	if e != nil {
		log.Fatal("初始化数据库连接失败，请检查配置")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	endpoint, _ := update.RepositoryURL(c.GitHubRepositoryURL)
	updater := &update.Manager{Endpoint: endpoint, Stop: stop}
	listener, e := net.Listen("tcp", c.Server.Listen)
	if e != nil {
		log.Fatal(e)
	}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 * 1024}
	failures := make(chan error, 1)
	serve := func(l net.Listener) {
		go func() {
			if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
				select {
				case failures <- err:
				default:
				}
			}
		}()
	}
	rebind := func(address string, save func() error) (string, error) {
		if ctx.Err() != nil {
			return "", fmt.Errorf("服务正在关闭，请稍后再保存配置")
		}
		next, err := net.Listen("tcp", address)
		if err != nil {
			return "", fmt.Errorf("无法监听新地址 %s，请检查地址及端口是否可用", address)
		}
		if err := save(); err != nil {
			_ = next.Close()
			return "", err
		}
		serve(next)
		_ = listener.Close()
		listener = next
		return next.Addr().String(), nil
	}
	app := server.NewWithConfigFile(c, store, updater, configPath, rebind, materialService)
	defer app.Close()
	srv.Handler = app
	if e = update.MarkReady(); e != nil {
		_ = listener.Close()
		log.Fatal(e)
	}
	go app.RunMaterialPreload(ctx)
	go app.RunScheduledTasks(ctx)
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				app.PruneSessions()
			}
		}
	}()
	log.Printf("SPD Helper V%s 启动，监听 %s", version.Current, listener.Addr())
	serve(listener)
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
		}
	case e = <-failures:
	}
	if e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
