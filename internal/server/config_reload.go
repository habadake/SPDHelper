package server

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"time"

	"nimaime/spdhelper/internal/config"
	"nimaime/spdhelper/internal/deptimport"
	"nimaime/spdhelper/internal/materials"
	"nimaime/spdhelper/internal/session"
	"nimaime/spdhelper/internal/spd"
	"nimaime/spdhelper/internal/update"
)

type reloadResult struct {
	Revision      string `json:"revision"`
	ListenAddress string `json:"listen_address,omitempty"`
	RefreshData   bool   `json:"refresh_data,omitempty"`
	RefreshPage   bool   `json:"refresh_page,omitempty"`
}

func (s *Server) reloadConfig(ctx context.Context, next config.Config, persist func() error, rebind Rebind) (reloadResult, error) {
	var result reloadResult
	// Keep the current clients and data sources stable for in-flight requests.
	if !s.configMu.TryLock() {
		return result, fmt.Errorf("当前有请求正在处理，请稍后再保存配置")
	}
	defer s.configMu.Unlock()

	current := s.Config
	directoryChanged := next.Server.DataDir != current.Server.DataDir
	spdChanged := !reflect.DeepEqual(next.SPD, current.SPD) || next.Server.SessionHours != current.Server.SessionHours
	oldDB, _ := s.Materials.(*materials.Service)
	nextDB := oldDB
	databaseChanged := next.Database != current.Database
	centerChanged := next.SPD.CenterDeptID != current.SPD.CenterDeptID
	if (directoryChanged || databaseChanged || spdChanged) && s.Imports != nil && s.Imports.Busy() {
		return result, fmt.Errorf("科室导入任务正在执行，请等任务完成后再保存这些配置")
	}

	var settings map[string]taskSettings
	store := s.Store
	if directoryChanged {
		var err error
		store, err = session.New(next.Server.DataDir)
		if err == nil {
			settings, err = loadTasks(next.Server.DataDir, "")
		}
		if err != nil {
			return result, fmt.Errorf("无法初始化新数据目录，请检查路径和权限")
		}
	}

	connectionChanged := next.Database.Host != current.Database.Host || next.Database.Port != current.Database.Port ||
		next.Database.Name != current.Database.Name || next.Database.Username != current.Database.Username ||
		next.Database.Password != current.Database.Password
	committed := false
	if databaseChanged {
		var err error
		nextDB, err = materials.Open(next)
		if err != nil {
			return result, fmt.Errorf("无法初始化数据库连接，请检查数据库设置")
		}
		defer func() {
			if !committed {
				_ = nextDB.DB.Close()
			}
		}()
		if connectionChanged {
			pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			err := nextDB.DB.PingContext(pingCtx)
			cancel()
			if err != nil {
				return result, fmt.Errorf("无法连接新数据库，请检查地址、库名和账号密码")
			}
		}
	}

	imports := s.Imports
	var source *deptimport.SQLSource
	if nextDB != nil && (directoryChanged || databaseChanged || centerChanged) {
		source = &deptimport.SQLSource{DB: nextDB.DB, CenterDeptID: next.SPD.CenterDeptID}
		if directoryChanged || imports == nil {
			var err error
			imports, err = deptimport.NewPersistent(source, filepath.Join(next.Server.DataDir, "dept-import-jobs"))
			if err != nil {
				return result, fmt.Errorf("无法读取或写入科室导入记录，请检查数据目录")
			}
		}
	}

	if next.Server.Listen != current.Server.Listen {
		if rebind == nil {
			return result, fmt.Errorf("当前服务无法切换监听地址")
		}
		address, err := rebind(next.Server.Listen, persist)
		if err != nil {
			return result, err
		}
		result.ListenAddress = address
	} else if err := persist(); err != nil {
		return result, err
	}

	s.Config, s.Store, s.Imports = next, store, imports
	if source != nil && imports != nil {
		imports.Source = source
	}
	if directoryChanged {
		s.configureTasks(settings)
	}
	if directoryChanged || spdChanged {
		s.SPD = &spd.Client{Config: next, Password: store.Password}
	}
	if directoryChanged || next.SupplierAccount != current.SupplierAccount {
		s.supplier = newSupplierProxy(store, next.SupplierAccount)
	}
	s.Updater.Endpoint, _ = update.RepositoryURL(next.GitHubRepositoryURL)
	if databaseChanged {
		s.Materials = nextDB
		if oldDB != nil {
			_ = oldDB.DB.Close()
		}
	}
	if connectionChanged {
		s.detailIndexes.Clear()
		s.stockIndexes.Clear()
	}
	committed = true
	result.RefreshData = connectionChanged || next.SPD.BaseURL != current.SPD.BaseURL
	if result.RefreshData {
		s.materialSnapshots.reset()
		select {
		case s.materialPreload <- struct{}{}:
		default:
		}
	}
	result.RefreshPage = directoryChanged || next.SPD.AppCode != current.SPD.AppCode ||
		next.SPD.BaseURL != current.SPD.BaseURL || next.Server.CookieSecure != current.Server.CookieSecure ||
		next.SupplierAccount != current.SupplierAccount
	return result, nil
}
