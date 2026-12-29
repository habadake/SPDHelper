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
	Title   string    `json:"title"`
	Next    time.Time `json:"next_run"`
	Last    time.Time `json:"last_run"`
	Result  string    `json:"result"`
	Failed  bool      `json:"failed"`
	Running bool      `json:"running"`
	Queued  bool      `json:"queued"`
	changed chan struct{}
}

func (t *scheduledTask) reset(settings taskSettings) {
	t.taskSettings = settings
	t.Next = time.Time{}
	if t.Enabled && t.ID == adjustmentTask {
		t.Next = time.Now()
	} else if t.Enabled {
		t.Next = time.Now().Add(time.Duration(t.Minutes) * time.Minute)
	} else {
		t.Queued = false
	}
	t.wake()
}

func (t *scheduledTask) wake() {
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
		t.Last, t.Result, t.Failed = time.Time{}, "", false
		t.Queued = false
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
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		s.taskMu.Lock()
		tasks := []scheduledTask{*s.tasks[snapshotTask], *s.tasks[importTask], *s.tasks[adjustmentTask]}
		s.taskMu.Unlock()
		respond(w, 200, tasks)
		return
	}
	t := s.tasks[r.PathValue("id")]
	if t == nil {
		respond(w, 404, map[string]string{"message": "任务不存在"})
		return
	}
	if r.Method == http.MethodPost {
		s.queueScheduledTask(w, t)
		return
	}
	var input struct {
		Enabled       *bool              `json:"enabled"`
		Minutes       int                `json:"interval_minutes"`
		Username      string             `json:"username"`
		NotifyEnabled *bool              `json:"notify_enabled"`
		NotifyLevel   *notificationLevel `json:"notify_level"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	var settings taskSettings
	if t.ID == adjustmentTask {
		var priority struct {
			Level notificationLevel `json:"notify_level"`
		}
		if d.Decode(&priority) != nil || d.Decode(new(any)) != io.EOF || !priority.Level.valid() {
			respond(w, 400, map[string]string{"message": "调价单失败告警仅允许调整 Bark 通知等级"})
			return
		}
		settings = adjustmentSettings(priority.Level)
	} else {
		if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || input.Enabled == nil {
			respond(w, 400, map[string]string{"message": "任务设置格式无效"})
			return
		}
		settings = taskSettings{Enabled: *input.Enabled, Minutes: input.Minutes, Username: strings.TrimSpace(input.Username)}
		if !settings.valid(t.ID) {
			respond(w, 400, map[string]string{"message": "请填写有效的分钟数，启用导入时须填写 SPD 账号"})
			return
		}
		if input.NotifyLevel != nil && !input.NotifyLevel.valid() {
			respond(w, 400, map[string]string{"message": "请选择有效的 Bark 通知等级"})
			return
		}
	}
	s.taskMu.Lock()
	if t.ID != adjustmentTask {
		settings.NotifyEnabled, settings.NotifyLevel = t.NotifyEnabled, t.NotifyLevel
		if input.NotifyEnabled != nil {
			settings.NotifyEnabled = *input.NotifyEnabled
		}
		if input.NotifyLevel != nil {
			settings.NotifyLevel = *input.NotifyLevel
		}
	}
	if err := saveTask(s.Config.Server.DataDir, t.ID, settings); err != nil {
		s.taskMu.Unlock()
		log.Printf("保存定时任务失败：%v", err)
		respond(w, 500, map[string]string{"message": "保存失败，请检查数据目录权限"})
		return
	}
	if settings.Enabled != t.Enabled || settings.Minutes != t.Minutes || settings.Username != t.Username {
		t.reset(settings)
	} else {
		t.taskSettings = settings
	}
	updated := *t
	s.taskMu.Unlock()
	respond(w, 200, updated)
}

func (s *Server) queueScheduledTask(w http.ResponseWriter, t *scheduledTask) {
	status, message := http.StatusAccepted, "已提交。点击「刷新状态」可查看执行结果。"
	s.taskMu.Lock()
	switch {
	case !t.Enabled:
		status, message = http.StatusConflict, "任务已停用"
	case t.Running || t.Queued:
		status, message = http.StatusConflict, "任务已在排队或执行中"
	default:
		t.Queued = true
		t.wake()
	}
	s.taskMu.Unlock()
	respond(w, status, map[string]string{"message": message})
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
		if t.Queued {
			next = time.Now()
		}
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
	if ctx.Err() != nil || !t.Enabled || t.Running || (!t.Queued && t.Next.After(time.Now())) {
		s.taskMu.Unlock()
		return
	}
	t.Running = true
	t.Queued = false
	t.Next = time.Time{}
	username, priority := t.Username, t.NotifyLevel
	s.taskMu.Unlock()

	result := "刷新成功"
	var err error
	switch t.ID {
	case snapshotTask:
		err = s.refreshMaterialSnapshot(ctx, true)
	case importTask:
		err = s.SPD.ImportBranchGoods(ctx, username)
		result = "已提交"
	case adjustmentTask:
		result, err = s.checkAdjustmentFailures(ctx, priority)
	}
	if err != nil {
		if t.ID != adjustmentTask {
			result = "执行失败"
		}
		if ctx.Err() == nil {
			if t.ID == importTask {
				log.Printf("院区产品一键导入失败：%v", err)
			} else {
				log.Printf("%s：%s (%T)", t.Title, result, err)
			}
		}
	} else if t.ID == importTask {
		log.Print("院区产品一键导入已提交")
	}
	s.taskMu.Lock()
	t.Running = false
	t.Last, t.Result, t.Failed = time.Now(), result, err != nil
	if t.Enabled && t.Next.IsZero() {
		t.Next = t.Last.Add(time.Duration(t.Minutes) * time.Minute)
	}
	// The adjustment monitor sends only failure events, never a polling result.
	notify, level := t.ID != adjustmentTask && t.NotifyEnabled, t.NotifyLevel
	s.taskMu.Unlock()

	if notify && ctx.Err() == nil {
		if err := s.sendNotification(ctx, t.Title, result, level); err != nil && ctx.Err() == nil {
			log.Printf("定时任务 %s 的 Bark 通知发送失败：%v", t.Title, err)
		}
	}
}
