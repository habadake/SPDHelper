package server_test

import (
	"archive/zip"
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

type materialRepo struct {
	calls         int
	last          materials.Filter
	supplierCalls int
	snapshotCalls int
}

func (m *materialRepo) Snapshot(context.Context, materials.Filter) (materials.Result, error) {
	m.snapshotCalls++
	row := make([]string, 26)
	row[0] = "42"
	return materials.Result{Columns: materials.Columns, Rows: [][]string{row}, SupplierIDs: []string{"prov-001"}, Total: 1}, nil
}

func (m *materialRepo) Search(_ context.Context, f materials.Filter) (materials.Result, error) {
	m.calls++
	m.last = f
	return materials.Result{Columns: materials.Columns, Rows: [][]string{{"42"}}, Total: 1, Page: f.Page, PageSize: f.PageSize}, nil
}
func (m *materialRepo) Export(ctx context.Context, f materials.Filter) (materials.Result, error) {
	return m.Search(ctx, f)
}
func (m *materialRepo) Suppliers(context.Context) ([]materials.Supplier, error) {
	m.supplierCalls++
	return []materials.Supplier{{ID: "prov-001", Name: "供方名称"}}, nil
}
func TestMaterialEndpointsRequireLiveSessionAndExportXLSX(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":200,"data":[]}`))
	}))
	defer upstream.Close()
	c := testConfig(t, upstream.URL)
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
	for _, path := range []string{"/api/materials", "/api/materials/export", "/api/materials/suppliers", "/api/materials/snapshot"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 401 || repo.calls != 0 || repo.supplierCalls != 0 {
			t.Fatal("未登录用户可调用数据库")
		}
	}
	req := httptest.NewRequest("GET", "/api/materials?spd_id=42&stopped=yes&supplier_id=prov-001", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || repo.last.SPDID != "42" || repo.last.Stopped != "yes" || repo.last.SupplierID != "prov-001" {
		t.Fatalf("检索接口错误: %d %s", w.Code, w.Body.String())
	}
	req = httptest.NewRequest("GET", "/api/materials/suppliers", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || repo.supplierCalls != 1 || !bytes.Contains(w.Body.Bytes(), []byte(`"id":"prov-001"`)) {
		t.Fatal("供应商下拉接口错误")
	}
	req = httptest.NewRequest("GET", "/api/materials?spd_id=bad", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 400 || repo.calls != 1 {
		t.Fatal("无效筛选调用了数据库")
	}
	req = httptest.NewRequest("GET", "/api/materials/export?name=test&supplier_id=prov-001", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || w.Header().Get("Content-Disposition") == "" {
		t.Fatalf("下载响应错误: %d %s", w.Code, w.Body.String())
	}
	if _, e = zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); e != nil {
		t.Fatal("导出不是有效的 XLSX ZIP")
	}
	req = httptest.NewRequest("POST", "/api/table-export", bytes.NewBufferString(`{"columns":["物资ID"],"rows":[["42"]]}`))
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	mediaType, params, err := mime.ParseMediaType(w.Header().Get("Content-Disposition"))
	if w.Code != 200 || err != nil || mediaType != "attachment" ||
		!regexp.MustCompile(`^transit_\d{8}_\d{6}\.xlsx$`).MatchString(params["filename"]) {
		t.Fatalf("表格导出响应错误: %d %s", w.Code, w.Header().Get("Content-Disposition"))
	}
	store.Delete(id)
	req = httptest.NewRequest("GET", "/api/materials", nil)
	req.AddCookie(&http.Cookie{Name: "spdhelper_session", Value: id})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != 401 || repo.calls != 2 {
		t.Fatal("撤销登录后仍可查询")
	}
}
