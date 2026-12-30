package main

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 simply --icon web/favicon.png --manifest none --arch amd64,arm64,386

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"

	"nimaime/spdhelper/internal/autostart"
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
	startup := flag.String("autostart", "", "管理开机自启动 (status、enable、disable)")
	flag.Parse()
	if *showVersion {
		fmt.Println("V" + version.Current)
		return
	}
	configPath, e := filepath.Abs(*path)
	if e != nil {
		log.Fatalf("无法解析配置文件路径: %v", e)
	}
	if *startup != "" {
		status, err := autostart.Manage(context.Background(), configPath, *startup)
		if err != nil {
			log.Fatal(err)
		}
		switch {
		case !status.Supported:
			fmt.Println("当前平台未提供开机自启动")
		case status.Enabled:
			fmt.Printf("%s：已启用\n", status.Method)
		default:
			fmt.Printf("%s：已关闭\n", status.Method)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	c, listener, e := loadStartupConfig(ctx, configPath)
	if e != nil {
		if errors.Is(e, context.Canceled) {
			return
		}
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
	endpoint, _ := update.RepositoryURL(c.GitHubRepositoryURL)
	updater := &update.Manager{Endpoint: endpoint, Stop: stop}
	if listener == nil {
		listener, e = net.Listen("tcp", c.Server.Listen)
		if e != nil {
			log.Fatal(e)
		}
	}
	var browserAddress atomic.Value
	browserAddress.Store(browserURL(listener.Addr()))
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
		browserAddress.Store(browserURL(next.Addr()))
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
	desktopDone := startDesktop(ctx, stop, func() string { return browserAddress.Load().(string) })
	defer func() {
		stop()
		select {
		case <-desktopDone:
		case <-time.After(time.Second):
		}
	}()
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

func browserURL(address net.Addr) string {
	tcp := address.(*net.TCPAddr)
	host, port, _ := net.SplitHostPort(tcp.String())
	if tcp.IP.IsUnspecified() {
		host = "localhost"
	}
	return (&url.URL{Scheme: "http", Host: net.JoinHostPort(host, port), Path: "/"}).String()
}
