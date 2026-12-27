package server_test

import (
	"net/http/httptest"
	"nimaime/spdhelper/internal/server"
	"nimaime/spdhelper/internal/session"
	"testing"
)

func TestDepartmentImportEndpointsRequireAuthentication(t *testing.T) {
	c := testConfig(t, "http://127.0.0.1:1")
	store, e := session.New(c.Server.DataDir)
	if e != nil {
		t.Fatal(e)
	}
	handler := server.New(c, store)
	for _, test := range []struct{ method, path string }{{"GET", "/api/dept-import/departments"}, {"POST", "/api/dept-import/jobs"}, {"GET", "/api/dept-import/jobs/unknown"}} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(test.method, test.path, nil))
		if response.Code != 401 {
			t.Fatalf("%s 未拒绝未登录访问: %d", test.path, response.Code)
		}
	}
}
