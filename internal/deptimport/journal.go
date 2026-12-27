package deptimport

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

var journalID = regexp.MustCompile(`^[a-f0-9]{32}$`)

func ownerHash(owner string) string {
	sum := sha256.Sum256([]byte(owner))
	return hex.EncodeToString(sum[:])
}

type journal struct {
	OwnerHash string `json:"owner_hash"`
	RequestID string `json:"request_id"`
	Job       Job    `json:"job"`
}

// Persist task metadata and an owner hash, never SPD credentials or session cookies.
func NewPersistent(source Source, dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	manager := New(source)
	manager.journalDir = dir
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if filepath.Ext(file.Name()) != ".json" {
			continue
		}
		id := file.Name()[:len(file.Name())-5]
		if !journalID.MatchString(id) {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, file.Name()))
		if err != nil {
			return nil, err
		}
		var saved journal
		if err = json.Unmarshal(raw, &saved); err != nil {
			return nil, err
		}
		if saved.Job.ID != id || saved.OwnerHash == "" || saved.RequestID == "" {
			continue
		}
		if !saved.Job.FinishedAt.IsZero() && time.Since(saved.Job.FinishedAt) > 24*time.Hour {
			_ = os.Remove(filepath.Join(dir, file.Name()))
			continue
		}
		if saved.Job.Status == "queued" || saved.Job.Status == "running" {
			saved.Job.Status = "failed"
			saved.Job.Stage = "任务因服务重启而停止"
			saved.Job.Error = "服务重启前可能已提交部分操作，请先核对原站结果；任务不会自动重放"
			saved.Job.FinishedAt = time.Now()
		}
		item := &entry{owner: saved.OwnerHash, requestID: saved.RequestID, job: saved.Job}
		manager.jobs[id] = item
		if err = manager.persist(item, saved.Job); err != nil {
			return nil, err
		}
	}
	return manager, nil
}
func (m *Manager) persist(item *entry, job Job) error {
	if m.journalDir == "" {
		return nil
	}
	raw, err := json.Marshal(journal{OwnerHash: item.owner, RequestID: item.requestID, Job: job})
	if err != nil {
		return err
	}
	path := filepath.Join(m.journalDir, job.ID+".json")
	if err = os.WriteFile(path+".tmp", raw, 0600); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
func (m *Manager) removeJournal(id string) {
	if m.journalDir != "" && journalID.MatchString(id) {
		_ = os.Remove(filepath.Join(m.journalDir, id+".json"))
	}
}
