package server

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	snapshotTask   = "material-snapshot"
	importTask     = "branch-import"
	adjustmentTask = "adjustment-failure"
	maxTaskMinutes = (1<<63 - 1) / int64(time.Minute)
)

type taskSettings struct {
	Enabled       bool              `json:"enabled"`
	Minutes       int               `json:"interval_minutes"`
	Username      string            `json:"username,omitempty"`
	NotifyEnabled bool              `json:"notify_enabled"`
	NotifyLevel   notificationLevel `json:"notify_level"`
}

func adjustmentSettings(level notificationLevel) taskSettings {
	if !level.valid() {
		level = notificationActive
	}
	return taskSettings{Enabled: true, Minutes: 1, NotifyEnabled: true, NotifyLevel: level}
}

func (t taskSettings) valid(id string) bool {
	if t.Minutes < 1 || int64(t.Minutes) > maxTaskMinutes {
		return false
	}
	switch id {
	case snapshotTask:
		return t.Username == ""
	case importTask:
		return len(t.Username) <= 200 && (!t.Enabled || t.Username != "")
	case adjustmentTask:
		return t == adjustmentSettings(t.NotifyLevel)
	}
	return false
}

func taskDB(dir string) (*sql.DB, error) {
	if dir == "" {
		return nil, errors.New("未设置数据目录")
	}
	return sql.Open("sqlite", filepath.Join(dir, "scheduled-tasks.sqlite")+"?_pragma=busy_timeout(3000)")
}

// Seed missing built-ins only. SQLite wins if cleanup of a legacy file is retried.
func loadTasks(dir, path string) (map[string]taskSettings, error) {
	var legacy struct {
		Server struct {
			Minutes  int    `json:"material_refresh_minutes"`
			Username string `json:"branch_import_username"`
		} `json:"server"`
	}
	var content []byte
	if path != "" {
		var err error
		content, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(content, &legacy); err != nil {
			return nil, err
		}
	}
	minutes := legacy.Server.Minutes
	if minutes == 0 {
		minutes = 30
	}
	username := strings.TrimSpace(legacy.Server.Username)
	settings := map[string]taskSettings{
		snapshotTask:   {Enabled: true, Minutes: minutes},
		importTask:     {Enabled: username != "", Minutes: minutes, Username: username},
		adjustmentTask: adjustmentSettings(notificationActive),
	}
	db, err := taskDB(dir)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS scheduled_tasks (
 id TEXT PRIMARY KEY, enabled INTEGER NOT NULL, interval_minutes INTEGER NOT NULL, username TEXT NOT NULL,
 notify_enabled INTEGER NOT NULL DEFAULT 0, notify_level TEXT NOT NULL DEFAULT 'active')`); err != nil {
		return nil, err
	}
	// Add both columns atomically for databases created before task notifications.
	var hasNotifications bool
	if err = tx.QueryRow("SELECT EXISTS(SELECT 1 FROM pragma_table_info('scheduled_tasks') WHERE name='notify_enabled')").Scan(&hasNotifications); err != nil {
		return nil, err
	}
	if !hasNotifications {
		if _, err = tx.Exec("ALTER TABLE scheduled_tasks ADD COLUMN notify_enabled INTEGER NOT NULL DEFAULT 0"); err != nil {
			return nil, err
		}
		if _, err = tx.Exec("ALTER TABLE scheduled_tasks ADD COLUMN notify_level TEXT NOT NULL DEFAULT 'active'"); err != nil {
			return nil, err
		}
	}
	if _, err = tx.Exec(`CREATE TABLE IF NOT EXISTS adjustment_alerts (
 source TEXT PRIMARY KEY, state TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	for id, t := range settings {
		if _, err = tx.Exec(`INSERT INTO scheduled_tasks(id,enabled,interval_minutes,username,notify_enabled)
 VALUES(?,?,?,?,?) ON CONFLICT(id) DO NOTHING`, id, t.Enabled, t.Minutes, t.Username, t.NotifyEnabled); err != nil {
			return nil, err
		}
		if err = tx.QueryRow(`SELECT enabled, interval_minutes, username, notify_enabled, notify_level
 FROM scheduled_tasks WHERE id=?`, id).Scan(&t.Enabled, &t.Minutes, &t.Username, &t.NotifyEnabled, &t.NotifyLevel); err != nil {
			return nil, err
		}
		if !t.valid(id) {
			if id != adjustmentTask {
				return nil, errors.New("定时任务间隔或账号无效")
			}
			// Only priority is configurable, even when loading an edited SQLite file.
			t = adjustmentSettings(t.NotifyLevel)
			if _, err = tx.Exec(`UPDATE scheduled_tasks SET enabled=1, interval_minutes=?, username='',
 notify_enabled=1, notify_level=? WHERE id=?`, t.Minutes, t.NotifyLevel, id); err != nil {
				return nil, err
			}
		}
		settings[id] = t
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	if hasLegacyTasks(content) {
		if err := removeLegacyTasks(path, content); err != nil {
			log.Printf("定时任务已保存到 SQLite，清理旧配置失败：%v", err)
		}
	}
	return settings, nil
}

func removeLegacyTasks(path string, content []byte) error {
	var doc, server map[string]json.RawMessage
	if err := json.Unmarshal(content, &doc); err != nil {
		return err
	}
	if err := json.Unmarshal(doc["server"], &server); err != nil {
		return err
	}
	delete(server, "material_refresh_minutes")
	delete(server, "branch_import_username")
	cleaned, err := json.MarshalIndent(server, "    ", "    ")
	if err != nil {
		return err
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	current, err := os.ReadFile(target)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, content) {
		return errors.New("配置文件已被修改")
	}
	if bytes.Contains(content, []byte("\r\n")) {
		cleaned = bytes.ReplaceAll(cleaned, []byte("\n"), []byte("\r\n"))
	}
	updated := bytes.Replace(content, doc["server"], cleaned, 1)
	if !json.Valid(updated) || hasLegacyTasks(updated) {
		return errors.New("无法定位旧任务配置")
	}
	return replaceConfigFile(target, updated)
}

func hasLegacyTasks(content []byte) bool {
	var doc struct {
		Server map[string]json.RawMessage `json:"server"`
	}
	return json.Unmarshal(content, &doc) == nil && (doc.Server["material_refresh_minutes"] != nil || doc.Server["branch_import_username"] != nil)
}

func saveTask(dir, id string, t taskSettings) error {
	if !t.valid(id) {
		return errors.New("定时任务设置无效")
	}
	db, err := taskDB(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.Exec(`UPDATE scheduled_tasks SET enabled=?, interval_minutes=?, username=?,
 notify_enabled=?, notify_level=? WHERE id=?`, t.Enabled, t.Minutes, t.Username, t.NotifyEnabled, t.NotifyLevel, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("未找到定时任务")
	}
	return nil
}
