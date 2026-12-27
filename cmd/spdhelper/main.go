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
	c, e := config.Load(*path)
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
	defer materialService.DB.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	endpoint, _ := update.RepositoryURL(c.GitHubRepositoryURL)
	updater := &update.Manager{Endpoint: endpoint, Stop: stop}
	srv := &http.Server{Addr: c.Server.Listen, Handler: server.NewWithUpdater(c, store, updater, materialService), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: time.Duration(c.SPD.TimeoutSeconds*3+c.Database.ExportTimeoutSeconds+30) * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 * 1024}
	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				store.Prune()
			}
		}
	}()
	listener, e := net.Listen("tcp", c.Server.Listen)
	if e != nil {
		log.Fatal(e)
	}
	defer listener.Close()
	if e = update.MarkReady(); e != nil {
		log.Fatal(e)
	}
	log.Printf("SPD Helper V%s 启动，监听 %s", version.Current, c.Server.Listen)
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if err := srv.Shutdown(shutdown); err != nil {
			_ = srv.Close()
		}
		e = <-done
	case e = <-done:
	}
	if e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
