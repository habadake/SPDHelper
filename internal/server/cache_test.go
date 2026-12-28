package server_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

func TestSnapshotAndLocalExportDoNotRequeryDatabase(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"code":200,"data":[]}`)) }))
	defer upstream.Close()
	c := testConfig(t, upstream.URL)
	c.Database.MaxExportRows = 1
	store, e := session.New(c.Server.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	id, e := store.Create(&spd.Session{Username: "admin", Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
	if e != nil {
		t.Fatal(e)
	}
	repo := &materialRepo{}
	handler := server.New(c, store, repo)
	req := httptest.NewRequest("GET", "/api/materials/snapshot", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || repo.snapshotCalls != 1 || repo.calls != 0 {
		t.Fatal("快照未使用完整数据接口")
	}
	var result struct {
		Rows        [][]string `json:"rows"`
		SupplierIDs []string   `json:"supplier_ids"`
	}
	if e = json.Unmarshal(w.Body.Bytes(), &result); e != nil || len(result.SupplierIDs) != 1 {
		t.Fatal("快照缺失供应商ID")
	}
	post := func(rows [][]string, authenticated bool) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(map[string]any{"rows": rows})
		req := httptest.NewRequest("POST", "/api/materials/export-local", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if authenticated {
			req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
		}
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, req)
		return response
	}
	if response := post(result.Rows, false); response.Code != 401 {
		t.Fatal("未登录可导出缓存")
	}
	response := post(result.Rows, true)
	if response.Code != 200 {
		t.Fatalf("本地缓存导出失败: %s", response.Body.String())
	}
	if _, e = zip.NewReader(bytes.NewReader(response.Body.Bytes()), int64(response.Body.Len())); e != nil {
		t.Fatal("本地导出 XLSX 无效")
	}
	if repo.calls != 0 || repo.snapshotCalls != 1 {
		t.Fatal("导出重新查询了数据库")
	}
	if response = post([][]string{{"bad"}}, true); response.Code != 400 {
		t.Fatal("接受了无效缓存列数")
	}
	if response = post(append(result.Rows, result.Rows...), true); response.Code != 422 {
		t.Fatal("未限制本地导出行数")
	}
	snapshot := func(query string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/api/materials/snapshot"+query, nil)
		req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if response = snapshot("?page=2&page_size=20"); response.Code != 200 || repo.snapshotCalls != 1 ||
		!bytes.Contains(response.Body.Bytes(), []byte(`"page":2,"page_size":20`)) {
		t.Fatal("全量请求未复用快照或丢失分页参数")
	}
	if response = snapshot("?refresh=1"); response.Code != 200 || repo.snapshotCalls != 2 {
		t.Fatal("手动全量刷新未查询数据库")
	}
	if response = snapshot("?enabled=no"); response.Code != 200 || repo.snapshotCalls != 3 {
		t.Fatal("范围查询未读取数据库")
	}
	if response = snapshot(""); response.Code != 200 || repo.snapshotCalls != 3 {
		t.Fatal("范围查询后未复用全量快照")
	}
}

func TestMaterialLayoutPersistenceAndProjectedExport(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(`{"code":200,"data":[]}`)) }))
	defer upstream.Close()
	c := testConfig(t, upstream.URL)
	store, err := session.New(c.Server.DataDir)
	if err != nil {
		t.Fatal(err)
	}
	create := func(username string) string {
		id, err := store.Create(&spd.Session{Username: username, Tag: "token", ExpiresAt: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	alice, bob := create("alice"), create("bob")
	handler := server.New(c, store, &materialRepo{})
	request := func(method, path, id string, body any) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		if id != "" {
			req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		return w
	}
	const path = "/api/materials/layout"
	order := make([]int, len(materials.Columns))
	for i := range order {
		order[i] = i
	}
	order[0], order[1] = order[1], order[0]
	layout := map[string]any{"order": order, "hidden": []int{1}, "widths": map[int]int{0: 250}, "sort": 0, "direction": "desc"}
	if w := request("GET", path, "", nil); w.Code != 401 {
		t.Fatalf("unauthenticated layout: %d", w.Code)
	}
	if w := request("PUT", path, alice, layout); w.Code != 200 {
		t.Fatalf("save: %d %s", w.Code, w.Body.String())
	}
	handler = server.New(c, store, &materialRepo{})
	if w := request("GET", path, alice, nil); w.Code != 200 || !bytes.Contains(w.Body.Bytes(), []byte(`"widths":{"0":250}`)) || !bytes.Contains(w.Body.Bytes(), []byte(`"hidden":[1]`)) {
		t.Fatalf("restore: %d %s", w.Code, w.Body.String())
	}
	if w := request("GET", path, bob, nil); w.Code != 200 || w.Body.String() != "null\n" {
		t.Fatalf("account isolation: %d %s", w.Code, w.Body.String())
	}
	layout["order"] = []int{0, 0}
	if w := request("PUT", path, alice, layout); w.Code != 400 {
		t.Fatalf("invalid layout: %d", w.Code)
	}
	row := make([]string, len(materials.Columns))
	row[0], row[7] = "00123", "测试耗材"
	w := request("POST", "/api/materials/export-local", alice, map[string]any{"rows": [][]string{row}, "columns": []int{7, 0}})
	if w.Code != 200 {
		t.Fatalf("projected export: %d %s", w.Code, w.Body.String())
	}
	archive, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range archive.File {
		if file.Name != "xl/worksheets/sheet1.xml" {
			continue
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		sheet, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || !bytes.Contains(sheet, []byte(`A1:B2`)) || !bytes.Contains(sheet, []byte(`名称`)) || !bytes.Contains(sheet, []byte(`00123`)) || bytes.Contains(sheet, []byte(`HIS编码`)) {
			t.Fatalf("unexpected projected worksheet: %s", sheet)
		}
		return
	}
	t.Fatal("missing worksheet")
}
