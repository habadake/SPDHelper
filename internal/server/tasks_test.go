package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/update"
	"nimaime/spdhelper/internal/version"
)

func TestTaskMigration(t *testing.T) {
	dir := t.TempDir()
	db, err := taskDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE scheduled_tasks (
 id TEXT PRIMARY KEY, enabled INTEGER NOT NULL, interval_minutes INTEGER NOT NULL, username TEXT NOT NULL)`)
	if err == nil {
		_, err = db.Exec("INSERT INTO scheduled_tasks VALUES(?,1,35,'')", snapshotTask)
	}
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.json")
	legacy := []byte(`{"server":{"material_refresh_minutes":45,"branch_import_username":" worker ","other":true},"custom":42}`)
	for i := 0; i < 2; i++ {
		if err := os.WriteFile(path, legacy, 0600); err != nil {
			t.Fatal(err)
		}
		tasks, err := loadTasks(dir, path)
		if err != nil {
			t.Fatal(err)
		}
		if tasks[snapshotTask] != (taskSettings{Enabled: true, Minutes: 35, NotifyLevel: notificationActive}) {
			t.Fatal(tasks)
		}
		want := taskSettings{Enabled: true, Minutes: 45, Username: "worker", NotifyLevel: notificationActive}
		if i == 1 {
			want = taskSettings{Minutes: 60, NotifyEnabled: true, NotifyLevel: notificationPassive}
		}
		if tasks[importTask] != want {
			t.Fatal(tasks)
		}
		if got := tasks[updateTask]; got.Enabled || got.DailyTime != "03:00" {
			t.Fatal(got)
		}
		b, err := os.ReadFile(path)
		var doc struct {
			Server struct{ Other bool }
			Custom int
		}
		if err != nil || json.Unmarshal(b, &doc) != nil || !doc.Server.Other || doc.Custom != 42 || hasLegacyTasks(b) {
			t.Fatalf("migration lost data or retained old fields: %s", b)
		}
		if err := saveTask(dir, importTask, taskSettings{Minutes: 60, NotifyEnabled: true, NotifyLevel: notificationPassive}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScheduledTaskSettings(t *testing.T) {
	var officer atomic.Bool
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUserRoleId") && officer.Load() {
			fmt.Fprint(w, `{"code":0,"data":["role-000358"]}`)
			return
		}
		fmt.Fprint(w, `{"code":0,"data":[]}`)
	}))
	defer upstream.Close()
	var c config.Config
	c.Server.DataDir = t.TempDir()
	c.Server.SessionHours = 1
	c.SPD.TimeoutSeconds = 2
	c.SPD.BaseURL = upstream.URL
	c.SPD.ValidatePath = "/validate"
	c.SPD.ValidateMethod = "POST"
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Create(&spd.Session{Username: "operator", Tag: "token", LoginResult: json.RawMessage(`{"data":{"userId":"operator"}}`), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	s := New(c, store).(*Server)
	request := func(method, suffix, body string, want int) string {
		t.Helper()
		req := httptest.NewRequest(method, "/api/scheduled-tasks"+suffix, strings.NewReader(body))
		req.AddCookie(&http.Cookie{Name: cookieName, Value: id})
		w := httptest.NewRecorder()
		s.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s %s: %d %s", method, suffix, w.Code, w.Body)
		}
		return w.Body.String()
	}
	const enable = `{"enabled":true,"interval_minutes":7,"username":" worker "}`
	request("GET", "", "", 403)
	request("PUT", "/branch-import", enable, 403)
	request("POST", "/material-snapshot/run", "", 403)
	officer.Store(true)
	var rows []scheduledTask
	if err := json.Unmarshal([]byte(request("GET", "", "", 200)), &rows); err != nil || len(rows) != 4 || !rows[0].Enabled || rows[1].Enabled || rows[0].Minutes != 30 || rows[1].Minutes != 30 || rows[0].NotifyEnabled || rows[0].NotifyLevel != notificationActive {
		t.Fatal(rows, err)
	}
	alert := rows[2]
	if alert.ID != adjustmentTask || !alert.Enabled || !alert.NotifyEnabled || alert.Minutes != 1 || alert.Next.IsZero() || alert.Next.After(time.Now()) {
		t.Fatal(alert)
	}
	request("POST", "/run", "", http.StatusNotFound)
	request("POST", "/unknown/run", "", http.StatusNotFound)
	request("POST", "/branch-import/run", "", http.StatusConflict)
	request("POST", "/material-snapshot/run", "", http.StatusAccepted)
	if !s.tasks[snapshotTask].Queued || s.tasks[adjustmentTask].Queued || s.tasks[importTask].Queued {
		t.Fatal("manual run should queue only the requested task")
	}
	request("POST", "/material-snapshot/run", "", http.StatusConflict)
	request("POST", "/adjustment-failure/run", "", http.StatusAccepted)
	request("POST", "/"+updateTask+"/run", "", http.StatusConflict)
	for _, body := range []string{
		`{"enabled":true}`, `{"enabled":true,"daily_time":"24:00"}`,
		`{"enabled":true,"daily_time":"3:00"}`, `{"enabled":true,"daily_time":"03:00","interval_minutes":5}`,
	} {
		request("PUT", "/"+updateTask, body, 400)
	}
	request("PUT", "/"+updateTask, `{"enabled":true,"daily_time":"04:25"}`, 200)
	if task := s.tasks[updateTask]; !task.Enabled || task.Next.Format(dailyTimeFormat) != "04:25" || !task.Next.After(time.Now()) {
		t.Fatal(task)
	}
	for _, body := range []string{
		`{}`, `{"notify_level":"bad"}`, `{"notify_level":"active","notify_enabled":false}`,
		`{"notify_level":"active","enabled":false}`, `{"notify_level":"active","interval_minutes":5}`,
		`{"notify_level":"active","username":"other"}`,
	} {
		request("PUT", "/"+adjustmentTask, body, 400)
	}
	request("PUT", "/"+adjustmentTask, `{"notify_level":"critical"}`, 200)
	if !s.tasks[adjustmentTask].Next.Equal(alert.Next) {
		t.Fatal("changing alert priority rescheduled the task")
	}
	request("PUT", "/unknown", enable, 404)
	request("PUT", "/material-snapshot", enable, 400)
	for _, body := range []string{`{"enabled":true,"interval_minutes":1}`, `{"enabled":false,"interval_minutes":0}`, `{"enabled":false,"interval_minutes":153722868}`, `{"interval_minutes":10}`} {
		request("PUT", "/branch-import", body, 400)
	}
	next := s.tasks[snapshotTask].Next
	request("PUT", "/branch-import", enable, 200)
	if s.tasks[snapshotTask].Next != next || time.Until(s.tasks[importTask].Next).Round(time.Minute) != 7*time.Minute {
		t.Fatal("unexpected reschedule")
	}
	if s.tasks[importTask].Queued {
		t.Fatal("enabling import should not queue a manual run")
	}
	request("POST", "/branch-import/run", "", http.StatusAccepted)
	next = s.tasks[importTask].Next
	request("PUT", "/branch-import", `{"enabled":true,"interval_minutes":7,"username":"worker","notify_level":"unknown"}`, 400)
	request("PUT", "/branch-import", `{"enabled":true,"interval_minutes":7,"username":"worker","notify_enabled":true,"notify_level":"timeSensitive"}`, 200)
	if s.tasks[importTask].Next != next {
		t.Fatal("changing notifications rescheduled the task")
	}
	request("PUT", "/branch-import", `{"enabled":true,"interval_minutes":8,"username":"worker"}`, 200)
	request("PUT", "/material-snapshot", `{"enabled":false,"interval_minutes":12}`, 200)
	s = New(c, store).(*Server)
	if s.tasks[adjustmentTask].taskSettings != adjustmentSettings(notificationCritical) {
		t.Fatal("alert priority not persisted")
	}
	if task := s.tasks[updateTask]; !task.Enabled || task.DailyTime != "04:25" {
		t.Fatal(task)
	}
	want := taskSettings{Enabled: true, Minutes: 8, Username: "worker", NotifyEnabled: true, NotifyLevel: notificationTimeSensitive}
	if !s.tasks[snapshotTask].Next.IsZero() || s.tasks[snapshotTask].Minutes != 12 || s.tasks[importTask].taskSettings != want {
		t.Fatal("settings not persisted")
	}
}

func TestSoftwareUpdateDailyRun(t *testing.T) {
	var calls atomic.Int64
	latest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		fmt.Fprintf(w, `{"tag_name":"v%s"}`, version.Current)
	}))
	defer latest.Close()
	var c config.Config
	c.Server.DataDir = t.TempDir()
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	updater := &update.Manager{Endpoint: latest.URL + "/releases/latest"}
	s := NewWithUpdater(c, store, updater).(*Server)
	job := s.tasks[updateTask]
	job.reset(taskSettings{Enabled: true, DailyTime: "21:35", NotifyLevel: notificationActive})
	now := time.Date(2026, 12, 31, 21, 36, 0, 0, time.FixedZone("UTC+8", 8*60*60))
	if next := job.nextRun(now); next.Format("2006-01-02 15:04") != "2027-01-01 21:35" || next.Location() != now.Location() {
		t.Fatal(next)
	}
	ctx := context.Background()
	s.runDueTask(ctx, job)
	if calls.Load() != 0 {
		t.Fatal("task ran before its scheduled time")
	}
	job.Next = time.Now().Add(-time.Minute)
	s.runDueTask(ctx, job)
	if calls.Load() != 1 || job.Result != "当前已是最新版本" || job.Failed ||
		!job.Next.After(job.Last) || job.Next.Format(dailyTimeFormat) != "21:35" {
		t.Fatal(job)
	}
	reloaded := NewWithUpdater(c, store, updater).(*Server).tasks[updateTask]
	if reloaded.Last.Unix() != job.Last.Unix() || reloaded.Result != job.Result || reloaded.Failed {
		t.Fatal(reloaded)
	}
}

func TestDisableTaskDuringRun(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	started, finish, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	s := &Server{Materials: snapshotRepository{load: func(ctx context.Context, _ materials.Filter) (materials.Result, error) {
		close(started)
		select {
		case <-finish:
		case <-ctx.Done():
		}
		return materials.Result{}, nil
	}}}
	job := &scheduledTask{ID: snapshotTask, changed: make(chan struct{}, 1)}
	go func() { defer close(done); s.runTaskLoop(ctx, job) }()
	s.taskMu.Lock()
	job.reset(taskSettings{Enabled: true, Minutes: 1})
	s.taskMu.Unlock()
	w := httptest.NewRecorder()
	s.queueScheduledTask(w, job)
	if w.Code != http.StatusAccepted {
		t.Fatal(w.Code, w.Body)
	}
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("manual run did not wake the scheduled task")
	}
	w = httptest.NewRecorder()
	s.queueScheduledTask(w, job)
	if w.Code != http.StatusConflict {
		t.Fatal(w.Code, w.Body)
	}
	s.taskMu.Lock()
	job.reset(taskSettings{Minutes: 1})
	s.taskMu.Unlock()
	close(finish)
	cancel()
	<-done
	if job.Running || job.Queued || !job.Next.IsZero() || job.Result != "刷新成功" {
		t.Fatal(job)
	}
}
