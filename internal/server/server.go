package server

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/update"
	"nimaime/spdhelper/web"
)

const cookieName = "spdhelper_session"

var publicPaths = [...]string{
	"/",
	"/app.js",
	"/change-bills.js",
	"/pickers.js", "/logistics.js", "/logistics-catalog.js", "/logistics-suppliers.js",
	"/epc.js", "/consume.js", "/consumption-summary.js",
	"/xlsx.full.min.js",
	"/zxing.min.js",
	"/zxing_reader.wasm",
	"/zxing-LICENSE.txt",
	"/xlsx-LICENSE.txt",
	"/style.css",
	"/material-cache.js",
	"/materials-page.js",
	"/material-change.js",
	"/dept-import.js",
	"/favicon.png",
}

type Server struct {
	Updater             *update.Manager
	Config              config.Config
	SPD                 *spd.Client
	Store               *session.Store
	supplier            *supplierProxy
	loginSlots          chan struct{}
	Materials           materials.Repository
	exportSlots         chan struct{}
	detailIndexes       sync.Map
	reportProgress      sync.Map
	stockIndexes        sync.Map
	Imports             *deptimport.Manager
	changeMu            sync.Mutex
	epcMu               sync.Mutex
	consumeMu           sync.Mutex
	logisticsSupplierMu sync.Mutex
}

func New(c config.Config, store *session.Store, repository ...materials.Repository) http.Handler {
	endpoint, _ := update.RepositoryURL(c.GitHubRepositoryURL)
	return NewWithUpdater(c, store, &update.Manager{Endpoint: endpoint}, repository...)
}

func NewWithUpdater(c config.Config, store *session.Store, updater *update.Manager, repository ...materials.Repository) http.Handler {
	s := &Server{Updater: updater, Config: c, SPD: &spd.Client{Config: c, Password: store.Password}, Store: store, loginSlots: make(chan struct{}, 4), exportSlots: make(chan struct{}, 1)}
	if len(repository) > 0 {
		s.Materials = repository[0]
	}
	if service, ok := s.Materials.(*materials.Service); ok {
		manager, err := deptimport.NewPersistent(&deptimport.SQLSource{DB: service.DB, CenterDeptID: c.SPD.CenterDeptID}, filepath.Join(c.Server.DataDir, "dept-import-jobs"))
		if err != nil {
			log.Printf("初始化科室导入任务记录失败 (%T)", err)
		} else {
			s.Imports = manager
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/spd-intranet", s.intranet)
	s.supplier = &supplierProxy{store: store, account: c.SupplierAccount, client: &http.Client{
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	mux.HandleFunc("GET /spd-supplier", s.supplier.entry)
	mux.HandleFunc("GET /spdhdi/static/", s.supplier.asset)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.me)
	mux.HandleFunc("POST /api/reports/consumption-summary", s.consumptionSummary)
	mux.HandleFunc("POST /api/reports/consumption-detail", s.consumptionDetail)
	mux.HandleFunc("POST /api/reports/consumption-detail/export", s.exportConsumptionDetail)
	mux.HandleFunc("POST /api/reports/stock/{direction}", s.stockReport)
	mux.HandleFunc("POST /api/reports/stock/{direction}/export", s.stockReport)
	mux.HandleFunc("GET /api/reports/export-progress/{id}", s.reportExportProgress)
	mux.HandleFunc("GET /api/logistics/suppliers", s.logistics)
	mux.HandleFunc("GET /api/logistics/suppliers/manage", s.logisticsSuppliers)
	mux.HandleFunc("POST /api/logistics/suppliers/manage", s.logisticsSuppliers)
	mux.HandleFunc("POST /api/logistics/query", s.logistics)
	mux.HandleFunc("GET /api/logistics/catalog", s.logisticsCatalog)
	mux.HandleFunc("POST /api/logistics/catalog", s.logisticsCatalog)
	mux.HandleFunc("GET /api/logistics/catalog/{id}", s.logisticsCatalog)
	mux.HandleFunc("POST /api/logistics/catalog/{id}", s.logisticsCatalog)
	mux.HandleFunc("POST /api/consume/preview", s.consume)
	mux.HandleFunc("POST /api/consume/save", s.consume)
	mux.HandleFunc("GET /api/epc/trace", s.epcTrace)
	mux.HandleFunc("GET /api/epc/exceptions", s.cabinetExceptions)
	mux.HandleFunc("POST /api/epc/pair", s.epcPair)
	mux.HandleFunc("GET /api/epc/scan", s.epcScan)
	mux.HandleFunc("POST /api/epc/scan", s.epcScan)
	mux.HandleFunc("POST /api/change-bills", s.changeBills)
	mux.HandleFunc("GET /api/change-bills/{id}/{mode}", s.changeBills)
	mux.HandleFunc("POST /api/change-bills/{id}/{mode}", s.changeBillAction)
	mux.HandleFunc("GET /api/table-layout/{id}", s.tableLayout)
	mux.HandleFunc("PUT /api/table-layout/{id}", s.tableLayout)
	mux.HandleFunc("POST /api/table-export", s.tableExport)
	mux.HandleFunc("GET /api/materials", s.materialSearch)
	mux.HandleFunc("GET /api/materials/history", s.materialHistory)
	mux.HandleFunc("POST /api/materials/change/preview", s.previewMaterialChange)
	mux.HandleFunc("POST /api/materials/change/submit", s.submitMaterialChange)
	mux.HandleFunc("GET /api/materials/export", s.materialExport)
	mux.HandleFunc("GET /api/materials/suppliers", s.materialSuppliers)
	mux.HandleFunc("GET /api/materials/snapshot", s.materialSnapshot)
	mux.HandleFunc("POST /api/materials/export-local", s.materialExportLocal)
	mux.HandleFunc("GET /api/materials/layout", s.materialLayout)
	mux.HandleFunc("PUT /api/materials/layout", s.materialLayout)
	mux.HandleFunc("GET /api/dept-import/departments", s.importDepartments)
	mux.HandleFunc("POST /api/dept-import/jobs", s.startImportJob)
	mux.HandleFunc("GET /api/dept-import/jobs/{id}", s.getImportJob)
	mux.HandleFunc("GET /api/version", s.versionInfo)
	mux.HandleFunc("GET /api/update/check", s.checkUpdate)
	mux.HandleFunc("POST /api/update/install", s.installUpdate)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { respond(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		if intranetRequest(r) {
			s.intranet(w, r)
			return
		}
		respond(w, 404, map[string]string{"message": "接口不存在"})
	})
	files := http.FileServer(http.FS(web.Files))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if !slices.Contains(publicPaths[:], r.URL.Path) {
			if intranetRequest(r) {
				s.intranet(w, r)
				return
			}
			http.NotFound(w, r)
			return
		}
		files.ServeHTTP(w, r)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		// Only the opaque supplier sandbox uses a frame ticket instead of
		// helper cookies. Keep the normal origin checks on every other route.
		if strings.HasPrefix(r.URL.Path, supplierAPIPrefix) {
			s.supplier.api(w, r)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				respond(w, 403, map[string]string{"message": "拒绝跨站请求"})
				return
			}
			if origin := r.Header.Get("Origin"); origin != "" {
				u, e := url.Parse(origin)
				if e != nil || !strings.EqualFold(u.Host, r.Host) {
					respond(w, 403, map[string]string{"message": "请求来源无效"})
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})
}
func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func (s *Server) setCookie(w http.ResponseWriter, id string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: id, Path: "/", Expires: expires, MaxAge: int(time.Until(expires).Seconds()), HttpOnly: true, Secure: s.Config.Server.CookieSecure, SameSite: http.SameSiteLaxMode})
}
func (s *Server) clearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: s.Config.Server.CookieSecure, SameSite: http.SameSiteLaxMode})
}
func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		respond(w, 415, map[string]string{"message": "请使用 JSON 请求"})
		return
	}
	select {
	case s.loginSlots <- struct{}{}:
		defer func() { <-s.loginSlots }()
	default:
		respond(w, 429, map[string]string{"message": "登录请求较多，请稍后重试"})
		return
	}
	var input struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&input); e != nil {
		respond(w, 400, map[string]string{"message": "登录请求无效"})
		return
	}
	var extra any
	if dec.Decode(&extra) != io.EOF {
		respond(w, 400, map[string]string{"message": "登录请求无效"})
		return
	}
	input.Username = strings.TrimSpace(input.Username)
	if input.Username == "" || input.Password == "" || len(input.Username) > 200 || len(input.Password) > 1024 {
		respond(w, 400, map[string]string{"message": "请输入用户名和密码"})
		return
	}
	v, e := s.SPD.Login(r.Context(), input.Username, input.Password)
	if e != nil {
		s.upstreamError(w, e)
		return
	}
	if e = s.Store.SaveCredentials(input.Username, input.Password); e != nil {
		respond(w, 500, map[string]string{"message": "无法保存登录凭据"})
		return
	}
	id, e := s.Store.Create(v)
	if e != nil {
		respond(w, 500, map[string]string{"message": "无法保存登录会话"})
		return
	}
	if old, e := r.Cookie(cookieName); e == nil {
		s.Store.Delete(old.Value)
	}
	s.setCookie(w, id, v.ExpiresAt)
	s.user(w, v)
}
func (s *Server) user(w http.ResponseWriter, v *spd.Session) {
	respond(w, 200, map[string]any{"app_version": s.Updater.Info().Current, "username": v.Username, "display_name": v.DisplayName, "origin_org_name": v.OriginOrgName, "origin_org_id": v.OriginOrgID, "expires_at": v.ExpiresAt, "spd_storage_key": s.Config.SPD.AppCode + "user"})
}
func (s *Server) upstreamError(w http.ResponseWriter, e error) {
	if errors.Is(e, spd.ErrAuth) {
		respond(w, 401, map[string]string{"message": "用户名、密码错误或 SPD 登录状态已失效，请重新登录"})
		return
	}
	respond(w, 502, map[string]string{"message": "暂时无法验证 SPD 登录状态，请检查内网连接或接口配置后重试"})
}
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "请先登录"})
		return
	}
	v, e := s.Store.Get(cookie.Value)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "登录已过期，请重新登录"})
		return
	}
	if e = s.SPD.Validate(r.Context(), v); e != nil {
		if errors.Is(e, spd.ErrAuth) {
			s.Store.Delete(cookie.Value)
			s.clearCookie(w)
		}
		s.upstreamError(w, e)
		return
	}
	if e = s.Store.Update(cookie.Value, v); e != nil {
		respond(w, 401, map[string]string{"message": "会话已失效，请重新登录"})
		return
	}
	s.user(w, v)
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie(cookieName); e == nil {
		s.Store.Delete(c.Value)
	}
	s.clearCookie(w)
	respond(w, 200, map[string]bool{"ok": true})
}
