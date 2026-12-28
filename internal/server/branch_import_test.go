package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/spd"
)

func TestScheduledBranchImport(t *testing.T) {
	var imports atomic.Int32
	submitted := make(chan struct{}, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/check":
			fmt.Fprint(w, `{"data":{"salt":"salt","randomCode":1}}`)
		case "/login":
			fmt.Fprint(w, `{"tag":"token","data":{"corpId":"hospital","branchId":"branch","userId":"operator"}}`)
		case "/validate":
			fmt.Fprint(w, `{"data":[]}`)
		case "/unitPackageService/baseData/branchGoods/importAll":
			if r.Method != "POST" || r.Header.Get("X-US") != "token" {
				t.Error("expected authenticated POST")
			}
			var body map[string]any
			want := map[string]any{"queryObject": map[string]any{"branchId": "branch", "hosId": "hospital", "userId": "operator"}}
			if json.NewDecoder(r.Body).Decode(&body) != nil || !reflect.DeepEqual(body, want) {
				t.Errorf("unexpected import body: %v", body)
			}
			if imports.Add(1) == 1 {
				submitted <- struct{}{}
			}
			fmt.Fprint(w, `{"code":0,"data":10}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer upstream.Close()
	var c config.Config

	c.Server.SessionHours = 1
	c.SPD.BaseURL = upstream.URL
	c.SPD.CheckPath = "/check"
	c.SPD.LoginPath = "/login"
	c.SPD.ValidateMethod = "POST"
	c.SPD.ValidatePath = "/validate"
	client := &spd.Client{Config: c, Password: func(user string) (string, error) {
		if user != "worker" {
			t.Errorf("unexpected account %q", user)
		}
		return "password", nil
	}}
	loads := 0
	repo := snapshotRepository{load: func(ctx context.Context, _ materials.Filter) (materials.Result, error) {
		loads++
		if loads == 2 {
			select {
			case <-submitted:
			case <-ctx.Done():
				t.Error("scheduled import did not run concurrently with snapshot")
			}
			return materials.Result{}, errors.New("database unavailable")
		}
		return materials.Result{Total: int64(loads)}, nil
	}}
	s := &Server{Config: c, SPD: client, Materials: repo}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.refreshMaterialSnapshot(ctx, false)
	if imports.Load() != 0 {
		t.Fatal("startup triggered import")
	}
	refresh := &scheduledTask{ID: snapshotTask, taskSettings: taskSettings{Enabled: true, Minutes: 30}}
	imp := &scheduledTask{ID: importTask, taskSettings: taskSettings{Enabled: true, Minutes: 30, Username: "worker"}}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); s.runDueTask(ctx, refresh) }()
	go func() { defer wg.Done(); s.runDueTask(ctx, imp) }()
	wg.Wait()
	if imports.Load() != 1 || loads != 2 {
		t.Fatal("expected one import and a scheduled refresh")
	}
	imp.Enabled = false
	imp.Next = time.Time{}
	refresh.Next = time.Time{}
	s.runDueTask(ctx, imp)
	s.runDueTask(ctx, refresh)
	if imports.Load() != 1 || loads != 3 {
		t.Fatal("disabling import should only refresh snapshot")
	}
}
