package server

import (
	"context"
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
	"nimaime/spdhelper/internal/version"
	"nimaime/spdhelper/web"
)

const cookieName = "spdhelper_session"
const informationOfficerRole = "role-000358"

var publicPaths = [...]string{
	"/",
	"/app.js",
	"/config-form.js",
	"/change-bills.js",
	"/workbook-export.js",
	"/purchase-orders.js",
	"/pickers.js", "/logistics.js", "/secondary-stock.js", "/level-stock.js", "/level-adjust.js", "/logistics-catalog.js", "/logistics-suppliers.js",
	"/epc.js", "/consume.js", "/consumption-summary.js", "/stock-classification.js",
	"/soap.js", "/spc-retry.js", "/scheduled-tasks.js",
	"/xlsx.full.min.js",
	"/zxing.min.js",
	"/zxing_reader.wasm",
	"/zxing-LICENSE.txt",
	"/xlsx-LICENSE.txt",
	"/style.css",
	"/material-cache.js",
	"/materials-page.js",
	"/material-change.js",
	"/dept-import.js", "/departments.js", "/permissions.js",
	"/favicon.png",
}

type Server struct {
	handler             http.Handler
	configMu            sync.RWMutex
	Updater             *update.Manager
	Config              config.Config
	SPD                 *spd.Client
	Store               *session.Store
	supplier            *supplierProxy
	loginSlots          chan struct{}
	Materials           materials.Repository
	materialSnapshots   materialSnapshotCache
	materialPreload     chan struct{}
	taskMu              sync.Mutex
	tasks               map[string]*scheduledTask
	tasksReady          bool
	exportSlots         chan struct{}
	detailIndexes       sync.Map
	reportProgress      sync.Map
	stockIndexes        sync.Map
	Imports             *deptimport.Manager
	changeMu            sync.Mutex
	epcMu               sync.Mutex
	consumeMu           sync.Mutex
	spcRetryMu          sync.Mutex
	levelAdjustMu       sync.Mutex
	logisticsSupplierMu sync.Mutex
	permissionMu        sync.Mutex
	purchaseOrderCloses sync.Map
}

func New(c config.Config, store *session.Store, repository ...materials.Repository) http.Handler {
	endpoint, _ := update.RepositoryURL(c.GitHubRepositoryURL)
	return NewWithUpdater(c, store, &update.Manager{Endpoint: endpoint}, repository...)
}

func NewWithUpdater(c config.Config, store *session.Store, updater *update.Manager, repository ...materials.Repository) http.Handler {
	return newHandler(c, store, updater, "", nil, repository...)
}

// Rebind opens the new listener before saving and returns its bound address.
type Rebind func(address string, save func() error) (string, error)

func NewWithConfigFile(c config.Config, store *session.Store, updater *update.Manager, path string, rebind Rebind, repository ...materials.Repository) *Server {
	return newHandler(c, store, updater, path, rebind, repository...)
}

func newHandler(c config.Config, store *session.Store, updater *update.Manager, configPath string, rebind Rebind, repository ...materials.Repository) *Server {
	s := &Server{
		Updater: updater, Config: c, SPD: &spd.Client{Config: c, Password: store.Password}, Store: store,
		loginSlots: make(chan struct{}, 4), exportSlots: make(chan struct{}, 1),
		materialPreload: make(chan struct{}, 1),
		tasks: map[string]*scheduledTask{
			snapshotTask:   {ID: snapshotTask, Title: "耗材全量更新", changed: make(chan struct{}, 1)},
			importTask:     {ID: importTask, Title: "院区产品一键导入", changed: make(chan struct{}, 1)},
			adjustmentTask: {ID: adjustmentTask, Title: "调价单失败告警", changed: make(chan struct{}, 1)},
			updateTask:     {ID: updateTask, Title: "软件自动更新", changed: make(chan struct{}, 1)},
		},
	}
	if settings, err := loadTasks(c.Server.DataDir, configPath); err != nil {
		log.Printf("初始化定时任务失败：%v", err)
	} else {
		s.configureTasks(settings)
	}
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
	s.supplier = newSupplierProxy(store, c.SupplierAccount)
	mux.HandleFunc("GET /spd-supplier", func(w http.ResponseWriter, r *http.Request) { s.supplier.entry(w, r) })
	mux.HandleFunc("GET /spdhdi/static/", func(w http.ResponseWriter, r *http.Request) { s.supplier.asset(w, r) })
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.me)
	mux.HandleFunc("GET /api/favorites", s.favorites)
	mux.HandleFunc("PUT /api/favorites", s.favorites)
	mux.HandleFunc("PUT /api/favorites/{page}", s.favorites)
	mux.HandleFunc("DELETE /api/favorites/{page}", s.favorites)
	editor := configEditor{path: configPath, requireSession: func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == http.MethodPut {
			s.configMu.RLock()
			defer s.configMu.RUnlock()
		}
		return s.requireInformationOfficer(w, r)
	}, save: func(ctx context.Context, c config.Config, persist func() error) (reloadResult, error) {
		return s.reloadConfig(ctx, c, persist, rebind)
	}}
	mux.HandleFunc("GET /api/settings/config", editor.serve)
	startup := s.autostartSettings(configPath)
	mux.HandleFunc("GET /api/settings/autostart", startup)
	mux.HandleFunc("PUT /api/settings/autostart", startup)
	mux.HandleFunc("GET /api/scheduled-tasks", s.scheduledTasks)
	mux.HandleFunc("PUT /api/scheduled-tasks/{id}", s.scheduledTasks)
	mux.HandleFunc("POST /api/scheduled-tasks/{id}/run", s.scheduledTasks)
	mux.HandleFunc("GET /api/soap/interfaces", s.soapInterfaces)
	mux.HandleFunc("POST /api/soap/call", s.soapCall)
	mux.HandleFunc("POST /api/spc-retry/preview", s.spcRetry)
	mux.HandleFunc("POST /api/spc-retry/run", s.spcRetry)
	mux.HandleFunc("POST /api/reports/consumption-summary", s.consumptionSummary)
	mux.HandleFunc("GET /api/reports/stock-classification/suppliers", s.stockClassificationSuppliers)
	mux.HandleFunc("POST /api/reports/stock-classification", s.stockClassification)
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
	mux.HandleFunc("POST "+catalogInsertPath, s.logisticsCatalog)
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
	mux.HandleFunc("GET /api/secondary-stock", s.secondaryStock)
	mux.HandleFunc("GET /api/secondary-stock/options", s.secondaryStockOptions)
	mux.HandleFunc("GET /api/secondary-stock/inventory", s.secondaryStockInventory)
	mux.HandleFunc("GET /api/level-stock", s.levelStock)
	mux.HandleFunc("POST /api/level-adjust/query", s.levelAdjust)
	mux.HandleFunc("POST /api/level-adjust/save", s.levelAdjust)
	mux.HandleFunc("POST /api/level-adjust/preview", s.levelAdjust)
	mux.HandleFunc("POST /api/level-adjust/deduct", s.levelAdjust)
	mux.HandleFunc("POST /api/change-details", s.changeDetails)
	mux.HandleFunc("POST /api/change-details/export", s.changeDetails)
	mux.HandleFunc("POST /api/change-bills", s.changeBills)
	mux.HandleFunc("GET /api/change-bills/{id}/{mode}", s.changeBills)
	mux.HandleFunc("POST /api/change-bills/{id}/transit-close", s.closeChangeTransit)
	mux.HandleFunc("POST /api/change-bills/{id}/{mode}", s.changeBillAction)
	mux.HandleFunc("POST /api/purchase-orders", s.purchaseOrders)
	mux.HandleFunc("GET /api/purchase-orders/suppliers", s.purchaseOrders)
	mux.HandleFunc("GET /api/purchase-orders/{billID}", s.purchaseOrders)
	mux.HandleFunc("POST /api/purchase-orders/{billID}/close", s.closePurchaseOrder)
	mux.HandleFunc("POST /api/purchase-orders/batch-close", s.batchClosePurchaseOrders)
	mux.HandleFunc("POST /api/purchase-orders/{billID}/lines/{lineID}/close", s.closePurchaseOrder)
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
	mux.HandleFunc("GET /api/departments", s.departments)
	mux.HandleFunc("GET /api/department-staff", s.departmentStaff)
	mux.HandleFunc("GET /api/department-staff/form", s.departmentStaff)
	mux.HandleFunc("GET /api/department-staff/addresses", s.departmentStaff)
	mux.HandleFunc("POST /api/department-staff", s.departmentStaff)
	mux.HandleFunc("POST /api/department-staff/reset-password", s.departmentStaff)
	mux.HandleFunc("GET /api/user-roles", s.userRoles)
	mux.HandleFunc("POST /api/user-roles/{action}", s.userRoles)
	mux.HandleFunc("GET /api/role-permissions", s.rolePermissions)
	mux.HandleFunc("GET /api/role-permissions/elements", s.rolePermissions)
	mux.HandleFunc("POST /api/role-permissions/{action}", s.rolePermissions)
	mux.HandleFunc("POST /api/departments", s.departments)
	mux.HandleFunc("GET /api/dept-import/departments", s.importDepartments)
	mux.HandleFunc("POST /api/dept-import/jobs", s.startImportJob)
	mux.HandleFunc("GET /api/dept-import/jobs/{id}", s.getImportJob)
	mux.HandleFunc("GET /api/version", s.versionInfo)
	mux.HandleFunc("GET /api/update/check", s.checkUpdate)
	mux.HandleFunc("POST /api/update/install", s.installUpdate)
	mux.HandleFunc("POST /api/update/upload", s.uploadUpdate)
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
	s.handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.configMu.RLock()
		timeout := time.Duration(s.Config.SPD.TimeoutSeconds*3+s.Config.Database.ExportTimeoutSeconds+30) * time.Second
		isConfigSave := r.Method == http.MethodPut && r.URL.Path == "/api/settings/config"
		if isConfigSave {
			s.configMu.RUnlock()
		} else {
			defer s.configMu.RUnlock()
		}
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(timeout))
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
		if isConfigSave {
			editor.serve(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	})
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

func (s *Server) PruneSessions() {
	s.configMu.RLock()
	defer s.configMu.RUnlock()
	s.Store.Prune()
}

func (s *Server) Close() {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	if service, ok := s.Materials.(*materials.Service); ok {
		_ = service.DB.Close()
	}
}

func newSupplierProxy(store *session.Store, account config.SupplierAccount) *supplierProxy {
	return &supplierProxy{store: store, account: account, client: &http.Client{
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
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
	canManage := s.SPD.HasRole(r.Context(), v, informationOfficerRole)
	id, e := s.Store.Create(v)
	if e != nil {
		respond(w, 500, map[string]string{"message": "无法保存登录会话"})
		return
	}
	if old, e := r.Cookie(cookieName); e == nil {
		s.Store.Delete(old.Value)
	}
	s.setCookie(w, id, v.ExpiresAt)
	s.user(w, v, canManage)
}
func (s *Server) user(w http.ResponseWriter, v *spd.Session, canManage bool) {
	respond(w, 200, map[string]any{
		"app_version": s.Updater.Info().Current, "app_release_date": version.ReleaseDate,
		"can_manage_application": canManage,
		"username":               v.Username, "display_name": v.DisplayName, "origin_org_name": v.OriginOrgName,
		"origin_org_id": v.OriginOrgID, "expires_at": v.ExpiresAt, "spd_storage_key": s.Config.SPD.AppCode + "user",
	})
}
func (s *Server) upstreamError(w http.ResponseWriter, e error) {
	if errors.Is(e, spd.ErrAuth) {
		respond(w, 401, map[string]string{"message": "用户名、密码错误或 SPD 登录状态已失效，请重新登录"})
		return
	}
	respond(w, 502, map[string]string{"message": "暂时无法验证 SPD 登录状态，请检查内网连接或接口配置后重试"})
}
func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	if v := s.validatedSession(w, r); v != nil {
		s.user(w, v, s.SPD.HasRole(r.Context(), v, informationOfficerRole))
	}
}

func (s *Server) requireSession(w http.ResponseWriter, r *http.Request) bool {
	return s.validatedSession(w, r) != nil
}

func (s *Server) requireInformationOfficer(w http.ResponseWriter, r *http.Request) bool {
	v := s.validatedSession(w, r)
	if v == nil {
		return false
	}
	if !s.SPD.HasRole(r.Context(), v, informationOfficerRole) {
		respond(w, 403, map[string]string{"message": "仅衡阳市中心医院信息员可执行此操作"})
		return false
	}
	return true
}

// validatedSession verifies both the local session and its current upstream validity.
func (s *Server) validatedSession(w http.ResponseWriter, r *http.Request) *spd.Session {
	cookie, e := r.Cookie(cookieName)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "请先登录"})
		return nil
	}
	v, e := s.Store.Get(cookie.Value)
	if e != nil {
		s.clearCookie(w)
		respond(w, 401, map[string]string{"message": "登录已过期，请重新登录"})
		return nil
	}
	if e = s.SPD.Validate(r.Context(), v); e != nil {
		if errors.Is(e, spd.ErrAuth) {
			s.Store.Delete(cookie.Value)
			s.clearCookie(w)
		}
		s.upstreamError(w, e)
		return nil
	}
	if e = s.Store.Update(cookie.Value, v); e != nil {
		respond(w, 401, map[string]string{"message": "会话已失效，请重新登录"})
		return nil
	}
	return v
}
func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie(cookieName); e == nil {
		s.Store.Delete(c.Value)
	}
	s.clearCookie(w)
	respond(w, 200, map[string]bool{"ok": true})
}
