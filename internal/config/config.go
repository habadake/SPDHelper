package config

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"nimaime/spdhelper/internal/update"
)

type SupplierAccount struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type Config struct {
	GitHubRepositoryURL string          `json:"github_repository_url"`
	BarkURL             string          `json:"bark_url"`
	BarkIconURL         string          `json:"bark_icon_url"`
	SupplierAccount     SupplierAccount `json:"supplier_account"`
	HISOracle           HISOracle       `json:"his_oracle"`
	SOAP                struct {
		SPDWSDLURL string `json:"spd_wsdl_url"`
		HRPURL     string `json:"hrp_url"`
	} `json:"soap"`
	Server struct {
		Listen       string `json:"listen"`
		CookieSecure bool   `json:"cookie_secure"`
		SessionHours int    `json:"session_hours"`
		DataDir      string `json:"data_dir"`
	} `json:"server"`
	SPD struct {
		CenterDeptID     string   `json:"center_dept_id"`
		BaseURL          string   `json:"base_url"`
		TimeoutSeconds   int      `json:"timeout_seconds"`
		CheckPath        string   `json:"check_path"`
		LoginPath        string   `json:"login_path"`
		ValidatePath     string   `json:"validate_path"`
		ValidateMethod   string   `json:"validate_method"`
		AppCode          string   `json:"app_code"`
		ProjectCode      string   `json:"project_code"`
		AuthFailureCodes []string `json:"auth_failure_codes"`
	} `json:"spd"`
	Database struct {
		Driver               string `json:"driver"`
		Host                 string `json:"host"`
		Port                 int    `json:"port"`
		Name                 string `json:"name"`
		Username             string `json:"username"`
		Password             string `json:"password"`
		ReadOnly             bool   `json:"read_only"`
		QueryTimeoutSeconds  int    `json:"query_timeout_seconds"`
		ExportTimeoutSeconds int    `json:"export_timeout_seconds"`
		MaxExportRows        int    `json:"max_export_rows"`
	} `json:"database"`
	TestAccount struct {
		Username string `json:"username"`
		Password string `json:"password"`
	} `json:"test_account"`
}

type HISOracle struct {
	Host           string `json:"host"`
	Port           int    `json:"port"`
	ServiceName    string `json:"service_name"`
	Username       string `json:"username"`
	Password       string `json:"password"`
	TimeoutSeconds int    `json:"timeout_seconds"`
}

func Load(path string) (Config, error) {
	b, e := os.ReadFile(path)
	if e != nil {
		return Config{}, e
	}
	return Parse(path, b)
}

func Parse(path string, b []byte) (Config, error) {
	var c Config
	if e := json.Unmarshal(b, &c); e != nil {
		return c, e
	}
	c.GitHubRepositoryURL = strings.TrimSpace(c.GitHubRepositoryURL)
	if _, e := update.RepositoryURL(c.GitHubRepositoryURL); e != nil {
		return c, e
	}
	c.BarkURL = strings.TrimSpace(c.BarkURL)
	c.BarkIconURL = strings.TrimSpace(c.BarkIconURL)
	if c.BarkURL != "" {
		endpoint, err := parseHTTPURL(c.BarkURL)
		if err != nil || strings.Trim(endpoint.Path, "/") == "" || endpoint.ForceQuery || endpoint.RawQuery != "" {
			return c, fmt.Errorf("bark_url 必须填写包含设备密钥的 HTTP 或 HTTPS 推送地址")
		}
		if c.BarkIconURL == "" {
			return c, fmt.Errorf("启用 Bark 通知时须填写 bark_icon_url")
		}
		c.BarkURL = strings.TrimRight(c.BarkURL, "/")
	}
	if c.BarkIconURL != "" {
		if _, err := parseHTTPURL(c.BarkIconURL); err != nil {
			return c, fmt.Errorf("bark_icon_url 必须是 HTTP 或 HTTPS 的绝对图片地址")
		}
	}
	c.SupplierAccount.Username = strings.TrimSpace(c.SupplierAccount.Username)
	if (c.SupplierAccount.Username == "") != (c.SupplierAccount.Password == "") {
		return c, fmt.Errorf("supplier_account 的 username 与 password 需同时配置或同时留空")
	}
	his := &c.HISOracle
	his.Host = strings.TrimSpace(his.Host)
	his.ServiceName = strings.TrimSpace(his.ServiceName)
	his.Username = strings.TrimSpace(his.Username)
	if his.Port == 0 {
		his.Port = 1521
	}
	if his.TimeoutSeconds == 0 {
		his.TimeoutSeconds = 30
	}
	if his.Port < 1 || his.Port > 65535 || his.TimeoutSeconds < 1 || his.TimeoutSeconds > 120 {
		return c, fmt.Errorf("his_oracle 的端口或超时配置无效")
	}
	if his.Host != "" || his.ServiceName != "" || his.Username != "" || his.Password != "" {
		if his.Host == "" || his.ServiceName == "" || his.Username == "" || his.Password == "" {
			return c, fmt.Errorf("his_oracle 的主机、服务名、用户名和密码需同时配置")
		}
	}
	u, e := url.Parse(c.SPD.BaseURL)
	if e != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return c, fmt.Errorf("spd.base_url 无效")
	}
	c.SPD.BaseURL = strings.TrimRight(c.SPD.BaseURL, "/")
	for _, setting := range []struct {
		key          string
		value        *string
		defaultValue string
	}{
		{"soap.spd_wsdl_url", &c.SOAP.SPDWSDLURL, "http://10.10.1.143:8099/spd/service/ws?wsdl"},
		{"soap.hrp_url", &c.SOAP.HRPURL, "http://10.10.1.143:8098/settle/service/ws"},
	} {
		*setting.value = strings.TrimSpace(*setting.value)
		if *setting.value == "" {
			*setting.value = setting.defaultValue
		}
		endpoint, err := url.Parse(*setting.value)
		if err != nil || endpoint.Hostname() == "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || endpoint.User != nil || endpoint.Fragment != "" {
			return c, fmt.Errorf("%s 无效", setting.key)
		}
	}
	if c.SPD.CenterDeptID == "" {
		c.SPD.CenterDeptID = "h00a2org-11899"
	}
	for _, p := range []string{c.SPD.CheckPath, c.SPD.LoginPath, c.SPD.ValidatePath} {
		if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") {
			return c, fmt.Errorf("SPD 接口路径必须以单个 / 开头")
		}
	}
	if c.Server.Listen == "" || c.Server.SessionHours < 1 || c.Server.SessionHours > 8760 || c.SPD.TimeoutSeconds < 1 || c.SPD.TimeoutSeconds > 120 || c.Server.DataDir == "" {
		return c, fmt.Errorf("服务监听、会话时间、数据目录或超时配置无效")
	}
	if c.SPD.ValidateMethod != "GET" && c.SPD.ValidateMethod != "POST" {
		return c, fmt.Errorf("validate_method 仅支持 GET/POST")
	}
	if !c.Database.ReadOnly {
		return c, fmt.Errorf("当前框架仅允许只读数据库配置")
	}
	if c.Database.Driver != "mysql" || c.Database.Host == "" || c.Database.Port < 1 || c.Database.Port > 65535 || c.Database.Name == "" {
		return c, fmt.Errorf("数据库连接配置无效，仅支持 MySQL")
	}
	if c.Database.QueryTimeoutSeconds == 0 {
		c.Database.QueryTimeoutSeconds = 45
	}
	if c.Database.ExportTimeoutSeconds == 0 {
		c.Database.ExportTimeoutSeconds = 120
	}
	if c.Database.MaxExportRows == 0 {
		c.Database.MaxExportRows = 50000
	}
	if c.Database.QueryTimeoutSeconds < 1 || c.Database.QueryTimeoutSeconds > 300 || c.Database.ExportTimeoutSeconds < 1 || c.Database.ExportTimeoutSeconds > 600 || c.Database.MaxExportRows < 1 || c.Database.MaxExportRows > 200000 {
		return c, fmt.Errorf("数据库查询超时或导出行数限制无效")
	}
	if !filepath.IsAbs(c.Server.DataDir) {
		c.Server.DataDir = filepath.Join(filepath.Dir(path), c.Server.DataDir)
	}
	return c, nil
}

func parseHTTPURL(address string) (*url.URL, error) {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") ||
		u.User != nil || strings.Contains(address, "#") {
		return nil, fmt.Errorf("无效的 HTTP 地址")
	}
	return u, nil
}
