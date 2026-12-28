package server

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type scheduledTask struct {
	taskSettings
	ID      string    `json:"id"`
	Next    time.Time `json:"next_run"`
	Last    time.Time `json:"last_run"`
	Result  string    `json:"result"`
	Running bool      `json:"running"`
	changed chan struct{}
}

func (t *scheduledTask) reset(settings taskSettings) {
	t.taskSettings = settings
	t.Next = time.Time{}
	if t.Enabled {
		t.Next = time.Now().Add(time.Duration(t.Minutes) * time.Minute)
	}
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

// Called at startup or with configMu held exclusively on data directory changes.
func (s *Server) configureTasks(settings map[string]taskSettings) {
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	s.tasksReady = true
	for id, t := range s.tasks {
		t.Last, t.Result = time.Time{}, ""
		t.reset(settings[id])
	}
}

func (s *Server) scheduledTasks(w http.ResponseWriter, r *http.Request) {
	if !s.requireInformationOfficer(w, r) {
		return
	}
	if !s.tasksReady {
		respond(w, 503, map[string]string{"message": "定时任务初始化失败，请检查服务日志"})
		return
	}
	if r.Method != http.MethodPut {
		s.taskMu.Lock()
		tasks := []scheduledTask{*s.tasks[snapshotTask], *s.tasks[importTask]}
		s.taskMu.Unlock()
		respond(w, 200, tasks)
		return
	}
	t := s.tasks[r.PathValue("id")]
	if t == nil {
		respond(w, 404, map[string]string{"message": "任务不存在"})
		return
	}
	var input struct {
		Enabled  *bool  `json:"enabled"`
		Minutes  int    `json:"interval_minutes"`
		Username string `json:"username"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.Enabled == nil {
		respond(w, 400, map[string]string{"message": "任务设置格式无效"})
		return
	}
	settings := taskSettings{Enabled: *input.Enabled, Minutes: input.Minutes, Username: strings.TrimSpace(input.Username)}
	if !settings.valid(t.ID) {
		respond(w, 400, map[string]string{"message": "请填写有效的分钟数，启用导入时须填写 SPD 账号"})
		return
	}
	s.taskMu.Lock()
	if err := saveTask(s.Config.Server.DataDir, t.ID, settings); err != nil {
		s.taskMu.Unlock()
		log.Printf("保存定时任务失败：%v", err)
		respond(w, 500, map[string]string{"message": "保存失败，请检查数据目录权限"})
		return
	}
	t.reset(settings)
	updated := *t
	s.taskMu.Unlock()
	respond(w, 200, updated)
}

func (s *Server) RunScheduledTasks(ctx context.Context) {
	var wg sync.WaitGroup
	for _, t := range s.tasks {
		wg.Add(1)
		go func() { defer wg.Done(); s.runTaskLoop(ctx, t) }()
	}
	wg.Wait()
}

func (s *Server) runTaskLoop(ctx context.Context, t *scheduledTask) {
	timer := time.NewTimer(0)
	defer timer.Stop()
	for {
		s.taskMu.Lock()
		next := t.Next
		s.taskMu.Unlock()
		var tick <-chan time.Time
		if !next.IsZero() {
			timer.Reset(time.Until(next))
			tick = timer.C
		}
		select {
		case <-ctx.Done():
			return
		case <-t.changed:
			continue
		case <-tick:
			s.runDueTask(ctx, t)
		}
	}
}

// Always take configMu before taskMu. A save can reschedule while a job runs.
func (s *Server) runDueTask(ctx context.Context, t *scheduledTask) {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	s.taskMu.Lock()
	if ctx.Err() != nil || !t.Enabled || t.Next.After(time.Now()) || t.Running {
		s.taskMu.Unlock()
		return
	}
	t.Running = true
	t.Next = time.Time{}
	username := t.Username
	s.taskMu.Unlock()

	result := "刷新成功"
	var err error
	switch t.ID {
	case snapshotTask:
		err = s.refreshMaterialSnapshot(ctx, true)
	case importTask:
		err = s.SPD.ImportBranchGoods(ctx, username)
		result = "已提交"
	}
	if err != nil {
		result = "执行失败"
		if ctx.Err() == nil {
			if t.ID == importTask {
				log.Printf("院区产品一键导入失败：%v", err)
			} else {
				log.Printf("耗材全量快照刷新失败 (%T)", err)
			}
		}
	} else if t.ID == importTask {
		log.Print("院区产品一键导入已提交")
	}
	s.taskMu.Lock()
	defer s.taskMu.Unlock()
	t.Running = false
	t.Last, t.Result = time.Now(), result
	if t.Enabled && t.Next.IsZero() {
		t.Next = t.Last.Add(time.Duration(t.Minutes) * time.Minute)
	}
}
