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
	maxTaskMinutes = (1<<63 - 1) / int64(time.Minute)
)

type taskSettings struct {
	Enabled  bool   `json:"enabled"`
	Minutes  int    `json:"interval_minutes"`
	Username string `json:"username,omitempty"`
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
	}
	return false
}

func taskDB(dir string) (*sql.DB, error) {
	if dir == "" {
		return nil, errors.New("未设置数据目录")
	}
	return sql.Open("sqlite", filepath.Join(dir, "scheduled-tasks.sqlite"))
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
		snapshotTask: {Enabled: true, Minutes: minutes},
		importTask:   {Enabled: username != "", Minutes: minutes, Username: username},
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
 id TEXT PRIMARY KEY, enabled INTEGER NOT NULL, interval_minutes INTEGER NOT NULL, username TEXT NOT NULL)`); err != nil {
		return nil, err
	}
	for id, t := range settings {
		if _, err = tx.Exec("INSERT INTO scheduled_tasks(id,enabled,interval_minutes,username) VALUES(?,?,?,?) ON CONFLICT(id) DO NOTHING", id, t.Enabled, t.Minutes, t.Username); err != nil {
			return nil, err
		}
		if err = tx.QueryRow("SELECT enabled,interval_minutes,username FROM scheduled_tasks WHERE id=?", id).Scan(&t.Enabled, &t.Minutes, &t.Username); err != nil {
			return nil, err
		}
		if !t.valid(id) {
			return nil, errors.New("定时任务间隔或账号无效")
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
	db, err := taskDB(dir)
	if err != nil {
		return err
	}
	defer db.Close()
	result, err := db.Exec("UPDATE scheduled_tasks SET enabled=?, interval_minutes=?, username=? WHERE id=?", t.Enabled, t.Minutes, t.Username, id)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.New("未找到定时任务")
	}
	return nil
}
