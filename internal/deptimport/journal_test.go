package deptimport

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestartDoesNotReplayUncertainTask(t *testing.T) {
	dir := t.TempDir()
	source := &fakeSource{}
	manager, err := NewPersistent(source, dir)
	if err != nil {
		t.Fatal(err)
	}
	id := strings.Repeat("a", 32)
	item := &entry{owner: ownerHash("secret-session-cookie"), requestID: "same-request", job: Job{ID: id, Status: "running", Total: 1, Stage: "正在导入"}}
	if err = manager.persist(item, item.job); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, id+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "secret-session-cookie") {
		t.Fatal("任务记录泄漏会话 Cookie")
	}
	restarted, err := NewPersistent(source, dir)
	if err != nil {
		t.Fatal(err)
	}
	job, ok := restarted.Get("secret-session-cookie", id)
	if !ok || job.Status != "failed" || !strings.Contains(job.Error, "不会自动重放") {
		t.Fatal("重启未标记不确定任务")
	}
	api := newAPI()
	same, err := restarted.Start("secret-session-cookie", Request{RequestID: "same-request", Departments: []string{"d2"}, Products: []Selection{{SPDID: "1", SupplierID: "p"}}}, api, func(context.Context) error { return nil })
	if err != nil || same.ID != id {
		t.Fatal("重启后同一请求创建了新任务")
	}
	if len(api.writes) != 0 {
		t.Fatal("重启后重放了业务写入")
	}
}
