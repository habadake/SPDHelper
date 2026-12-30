package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"nimaime/spdhelper/internal/version"
)

var tagPattern = regexp.MustCompile(`^[vV]?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

func RepositoryURL(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "github.com") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return "", fmt.Errorf("github_repository_url 必须为 https://github.com/owner/repo")
	}
	path := strings.TrimSuffix(strings.Trim(u.Path, "/"), ".git")
	if !repoPattern.MatchString(path) || strings.Contains(path, "..") {
		return "", fmt.Errorf("GitHub 仓库地址无效")
	}
	return "https://api.github.com/repos/" + path + "/releases/latest", nil
}

func parseVersion(tag string) ([3]uint64, bool) {
	var result [3]uint64
	m := tagPattern.FindStringSubmatch(tag)
	if m == nil {
		return result, false
	}
	for i := range result {
		n, err := strconv.ParseUint(m[i+1], 10, 64)
		if err != nil {
			return result, false
		}
		result[i] = n
	}
	return result, true
}

func newer(tag string) bool {
	a, ok := parseVersion(tag)
	b, _ := parseVersion(version.Current)
	if !ok {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

type asset struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type release struct {
	Tag        string  `json:"tag_name"`
	Body       string  `json:"body"`
	Draft      bool    `json:"draft"`
	Prerelease bool    `json:"prerelease"`
	Assets     []asset `json:"assets"`
}

type Status struct {
	Current     string `json:"current"`
	Latest      string `json:"latest,omitempty"`
	Configured  bool   `json:"configured"`
	Available   bool   `json:"available"`
	Installable bool   `json:"installable"`
	Notes       string `json:"notes,omitempty"`
	DownloadURL string `json:"download_url,omitempty"`
	Message     string `json:"message,omitempty"`
}

type Manager struct {
	Endpoint   string
	Stop       func()
	mu         sync.Mutex
	started    bool
	parentPipe *os.File
}

func (m *Manager) Info() Status {
	return Status{Current: "V" + version.Current, Configured: m != nil && m.Endpoint != ""}
}

func assetName() string {
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	return "spdhelper-" + runtime.GOOS + "-" + runtime.GOARCH + suffix
}

func (m *Manager) latest(ctx context.Context) (Status, asset, error) {
	status := m.Info()
	if !status.Configured {
		status.Message = "尚未配置 GitHub 仓库地址"
		return status, asset{}, nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.Endpoint, nil)
	if err != nil {
		return status, asset{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
	if err != nil {
		return status, asset{}, fmt.Errorf("连接 GitHub 失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		status.Message = "仓库不存在、尚未发布正式 Release 或仓库不可公开访问"
		return status, asset{}, nil
	}
	if resp.StatusCode != 200 {
		return status, asset{}, fmt.Errorf("GitHub 返回 HTTP %d", resp.StatusCode)
	}
	var r release
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&r); err != nil {
		return status, asset{}, err
	}
	if _, ok := parseVersion(r.Tag); !ok || r.Draft || r.Prerelease {
		return status, asset{}, fmt.Errorf("正式 Release 版本标签无效")
	}
	status.Latest = "V" + strings.TrimLeft(r.Tag, "vV")
	status.Notes = r.Body
	status.Available = newer(r.Tag)
	if !status.Available {
		status.Message = "当前已是最新版本"
		return status, asset{}, nil
	}
	for _, a := range r.Assets {
		if a.Name == assetName() && a.ID > 0 && a.Size > 0 && a.Size <= 512<<20 {
			if len(a.Digest) != 71 || !strings.HasPrefix(a.Digest, "sha256:") {
				status.Message = "Release 缺少 SHA256 摘要"
				break
			}
			if _, err := hex.DecodeString(a.Digest[7:]); err != nil {
				break
			}
			status.Installable = m.Stop != nil && deployedExecutable()
			if repo, ok := strings.CutPrefix(m.Endpoint, "https://api.github.com/repos/"); ok {
				status.DownloadURL = "https://github.com/" + strings.TrimSuffix(repo, "/releases/latest") + "/releases/download/" + r.Tag + "/" + a.Name
			}
			if !status.Installable {
				status.Message = "请使用正式编译的可执行文件运行服务后更新"
			}
			return status, a, nil
		}
	}
	if status.Message == "" {
		status.Message = "Release 缺少适用的安装文件 " + assetName()
	}
	return status, asset{}, nil
}

func (m *Manager) Check(ctx context.Context) (Status, error) {
	status, _, err := m.latest(ctx)
	return status, err
}

func deployedExecutable() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	name := strings.ToLower(filepath.Base(exe))
	return !strings.HasPrefix(name, "__debug_bin") && !strings.Contains(strings.ToLower(exe), "go-build")
}

// Install rechecks the release before downloading; the client cannot supply a URL.
func (m *Manager) Install(ctx context.Context, expected string) error {
	return m.install(ctx, expected, nil)
}

// InstallUpload validates the upload against fresh GitHub Release metadata.
func (m *Manager) InstallUpload(ctx context.Context, expected string, body io.Reader) error {
	return m.install(ctx, expected, body)
}

func (m *Manager) install(ctx context.Context, expected string, upload io.Reader) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return fmt.Errorf("已有更新正在执行")
	}
	status, a, err := m.latest(ctx)
	if err != nil {
		return err
	}
	if !status.Installable || status.Latest != expected {
		return fmt.Errorf("可用版本已变化或无法安装，请重新检查更新")
	}
	return m.stage(ctx, status, a, upload)
}

// InstallLatest checks and stages an available release under the same lock as a manual install.
// The caller shuts down the server after recording that installation was staged.
func (m *Manager) InstallLatest(ctx context.Context) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		return Status{}, fmt.Errorf("已有更新正在执行")
	}
	status, a, err := m.latest(ctx)
	if err != nil || !status.Installable {
		return status, err
	}
	return status, m.stage(ctx, status, a, nil)
}

func (m *Manager) stage(ctx context.Context, status Status, a asset, upload io.Reader) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dir, err := os.MkdirTemp(filepath.Dir(exe), ".spdhelper-update-")
	if err != nil {
		return err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(dir)
		}
	}()
	candidate := filepath.Join(dir, a.Name)
	if upload == nil {
		err = m.download(ctx, a, candidate)
	} else {
		err = writeVerifiedAsset(upload, a, candidate)
	}
	if err != nil {
		return err
	}
	pipe, err := launchWorker(exe, dir, candidate, status.Latest)
	if err != nil {
		return err
	}
	m.parentPipe = pipe
	m.started = true
	success = true
	return nil
}

func (m *Manager) download(ctx context.Context, a asset, path string) error {
	endpoint := strings.TrimSuffix(m.Endpoint, "/latest") + "/assets/" + strconv.FormatInt(a.ID, 10)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("下载失败 HTTP %d", resp.StatusCode)
	}
	return writeVerifiedAsset(resp.Body, a, path)
}

func writeVerifiedAsset(body io.Reader, a asset, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		return err
	}
	hash := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(f, hash), io.LimitReader(body, a.Size+1))
	closeErr := f.Close()
	if copyErr != nil {
		return copyErr
	}
	if closeErr != nil {
		return closeErr
	}
	if n != a.Size || !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), a.Digest[7:]) {
		return fmt.Errorf("安装包大小或 SHA256 与 GitHub Release 不匹配")
	}
	return nil
}
