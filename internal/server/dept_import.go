package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
)

type importAPI struct {
	client  *spd.Client
	session *spd.Session
	store   *session.Store
	owner   string
}

func (a *importAPI) Do(ctx context.Context, path string, payload any) (map[string]json.RawMessage, error) {
	if _, e := a.store.Get(a.owner); e != nil {
		return nil, spd.ErrAuth
	}
	method := "POST"
	if path == deptimport.PackageSetPath {
		method = "PUT"
	}
	obj, e := a.client.DoJSON(ctx, a.session, method, path, payload)
	if errors.Is(e, spd.ErrAuth) {
		a.store.Delete(a.owner)
	}
	if e == nil {
		if err := a.store.Update(a.owner, a.session); err != nil {
			return nil, spd.ErrAuth
		}
	}
	return obj, e
}
func (a *importAPI) Check(ctx context.Context) error {
	if _, e := a.store.Get(a.owner); e != nil {
		return spd.ErrAuth
	}
	e := a.client.Validate(ctx, a.session)
	if errors.Is(e, spd.ErrAuth) {
		a.store.Delete(a.owner)
	}
	if e == nil {
		e = a.store.Update(a.owner, a.session)
	}
	return e
}
func (s *Server) importDepartments(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Imports == nil {
		respond(w, 503, map[string]string{"message": "科室导入服务尚未初始化"})
		return
	}
	departments, e := s.Imports.Source.Departments(r.Context())
	if e != nil {
		s.materialError(w, e)
		return
	}
	respond(w, 200, map[string]any{"departments": departments, "target_name": "SPD运营中心"})
}
func (s *Server) startImportJob(w http.ResponseWriter, r *http.Request) {
	if !s.requireSession(w, r) {
		return
	}
	if s.Imports == nil {
		respond(w, 503, map[string]string{"message": "科室导入服务尚未初始化"})
		return
	}
	if r.Header.Get("Content-Type") != "application/json" {
		respond(w, 415, map[string]string{"message": "请使用 JSON 请求"})
		return
	}
	var input deptimport.Request
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024*1024))
	decoder.DisallowUnknownFields()
	if e := decoder.Decode(&input); e != nil {
		respond(w, 400, map[string]string{"message": "导入请求无效"})
		return
	}
	var extra any
	if decoder.Decode(&extra) != io.EOF {
		respond(w, 400, map[string]string{"message": "导入请求无效"})
		return
	}
	if e := input.Package.Validate(); e != nil {
		respond(w, 400, map[string]string{"message": e.Error()})
		return
	}
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		respond(w, 401, map[string]string{"message": "请先登录"})
		return
	}
	login, e := s.Store.Get(cookie.Value)
	if e != nil {
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	api := &importAPI{client: s.SPD, session: login, store: s.Store, owner: cookie.Value}
	job, e := s.Imports.Start(cookie.Value, input, api, api.Check)
	if e != nil {
		respond(w, 400, map[string]string{"message": e.Error()})
		return
	}
	respond(w, 202, job)
}
func (s *Server) getImportJob(w http.ResponseWriter, r *http.Request) {
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		respond(w, 401, map[string]string{"message": "请先登录"})
		return
	}
	if _, e = s.Store.Get(cookie.Value); e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "登录已失效"})
		return
	}
	if s.Imports == nil {
		respond(w, 503, map[string]string{"message": "科室导入服务尚未初始化"})
		return
	}
	job, ok := s.Imports.Get(cookie.Value, r.PathValue("id"))
	if !ok {
		respond(w, 404, map[string]string{"message": "导入任务不存在或已过期，请先核对原站结果，勿重复提交"})
		return
	}
	respond(w, 200, job)
}
