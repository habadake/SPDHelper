package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/materials"
)

func TestAdjustmentAlerts(t *testing.T) {
	spdDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer spdDB.Close()
	spdDB.SetMaxOpenConns(1)
	exec := func(q string) {
		t.Helper()
		if _, err := spdDB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE TABLE adjust_price_main(id TEXT PRIMARY KEY, status INTEGER);
 INSERT INTO adjust_price_main VALUES ('old',60),('rejected',40),('AD2',30),('AD1',50)`)
	var reject atomic.Bool
	messages := make(chan map[string]string, 16)
	bark := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg map[string]string
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
		}
		messages <- msg
		if reject.Load() {
			fmt.Fprint(w, `{"code":500}`)
			return
		}
		fmt.Fprint(w, `{"code":200}`)
	}))
	defer bark.Close()
	dir := t.TempDir()
	s := &Server{Materials: &materials.Service{DB: spdDB, QueryTimeout: time.Second}}
	s.Config.Server.DataDir = dir
	s.Config.BarkURL = bark.URL
	// Reload settings on every scan to cover restarts and keep no in-memory deduplication state.
	scan := func(failed bool, want string) {
		t.Helper()
		settings, err := loadTasks(dir, "")
		if err != nil {
			t.Fatal(err)
		}
		job := &scheduledTask{ID: adjustmentTask, taskSettings: settings[adjustmentTask]}
		job.NotifyLevel = notificationTimeSensitive
		s.runDueTask(context.Background(), job)
		if job.Failed != failed || job.Last.IsZero() || job.Next.Sub(job.Last) != time.Minute || job.Running {
			t.Fatalf("unexpected job result: %+v", job)
		}
		if want != "" {
			select {
			case msg := <-messages:
				if msg["title"] != "调价单生效失败" || !strings.HasSuffix(msg["body"], want) ||
					strings.Contains(msg["body"], "old") || strings.Contains(msg["body"], "rejected") || msg["level"] != "timeSensitive" {
					t.Fatal(msg)
				}
			default:
				t.Fatalf("missing alert for %s: %v", want, job.Result)
			}
		}
		if len(messages) != 0 {
			t.Fatal("unexpected Bark notification", <-messages)
		}
	}
	scan(false, "")
	exec("UPDATE adjust_price_main SET status=60 WHERE id IN ('AD1','AD2')")
	scan(false, "AD1、AD2")
	scan(false, "")
	exec("ALTER TABLE adjust_price_main RENAME TO offline")
	scan(true, "")
	exec("ALTER TABLE offline RENAME TO adjust_price_main")
	scan(false, "")
	exec("UPDATE adjust_price_main SET status=50")
	scan(false, "")
	exec("UPDATE adjust_price_main SET status=60 WHERE id='AD2'")
	reject.Store(true)
	scan(true, "AD2")
	reject.Store(false)
	scan(false, "AD2")
	scan(false, "")
	s.Config.Database.Name = "another"
	exec("DELETE FROM adjust_price_main")
	scan(false, "")
	s.Config.BarkURL = ""
	exec("INSERT INTO adjust_price_main VALUES ('AD3',60)")
	scan(true, "")
	exec("UPDATE adjust_price_main SET status=50")
	s.Config.BarkURL = bark.URL
	scan(false, "AD3")
	scan(false, "")
}

func TestAdjustmentTaskAlwaysEnabled(t *testing.T) {
	dir := t.TempDir()
	if _, err := loadTasks(dir, ""); err != nil {
		t.Fatal(err)
	}
	db, err := taskDB(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`UPDATE scheduled_tasks SET enabled=0, interval_minutes=99,
 notify_enabled=0, notify_level='passive' WHERE id=?`, adjustmentTask); err != nil {
		t.Fatal(err)
	}
	settings, err := loadTasks(dir, "")
	if err != nil || settings[adjustmentTask] != adjustmentSettings(notificationPassive) {
		t.Fatal(settings, err)
	}
}
