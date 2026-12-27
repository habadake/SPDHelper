package deptimport

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

type Request struct {
	RequestID   string         `json:"request_id"`
	Departments []string       `json:"department_ids"`
	Products    []Selection    `json:"products"`
	Package     PackageOptions `json:"package"`
}
type Job struct {
	ID                string             `json:"id"`
	Status            string             `json:"status"`
	Stage             string             `json:"stage"`
	CurrentDepartment string             `json:"current_department"`
	Percent           int                `json:"percent"`
	Total             int                `json:"total"`
	Completed         int                `json:"completed"`
	Eligible          int                `json:"eligible"`
	Disabled          int                `json:"disabled"`
	Missing           int                `json:"missing"`
	Error             string             `json:"error"`
	Results           []DepartmentResult `json:"results"`
	PackageResults    []PackageResult    `json:"package_results"`
	PackageTotal      int                `json:"package_total"`
	PackageCompleted  int                `json:"package_completed"`
	FinishedAt        time.Time          `json:"finished_at"`
}
type entry struct {
	mu               sync.Mutex
	owner, requestID string
	job              Job
}
type Manager struct {
	Source     Source
	mu         sync.Mutex
	jobs       map[string]*entry
	journalDir string
	running    int
}

func New(source Source) *Manager { return &Manager{Source: source, jobs: map[string]*entry{}} }

func (m *Manager) Busy() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.running > 0
}

func (m *Manager) Get(owner, id string) (Job, bool) {
	owner = ownerHash(owner)
	m.mu.Lock()
	e := m.jobs[id]
	m.mu.Unlock()
	if e == nil || e.owner != owner {
		return Job{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	job := e.job
	job.Results = append([]DepartmentResult(nil), e.job.Results...)
	job.PackageResults = append([]PackageResult(nil), e.job.PackageResults...)
	return job, true
}
func (m *Manager) Start(owner string, request Request, api API, check func(context.Context) error) (Job, error) {
	if _, ok := m.Source.(PackageSource); ok {
		if err := request.Package.Validate(); err != nil {
			return Job{}, err
		}
	}
	owner = ownerHash(owner)
	if request.RequestID == "" || len(request.RequestID) > 128 || len(request.Products) < 1 || len(request.Products) > 50000 || len(request.Departments) < 1 || len(request.Departments) > 2000 {
		return Job{}, fmt.Errorf("请选择有效产品和科室，产品最多 50000 条")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, e := range m.jobs {
		e.mu.Lock()
		job := e.job
		e.mu.Unlock()
		if !job.FinishedAt.IsZero() && time.Since(job.FinishedAt) > 24*time.Hour {
			delete(m.jobs, id)
			m.removeJournal(id)
			continue
		}
		if e.owner == owner && e.requestID == request.RequestID {
			return job, nil
		}
		if e.owner == owner && (job.Status == "queued" || job.Status == "running") {
			return Job{}, fmt.Errorf("已有导入任务正在执行，请等待完成")
		}
	}
	if len(m.jobs) >= 1000 {
		return Job{}, fmt.Errorf("任务较多，请稍后重试")
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return Job{}, err
	}
	job := Job{ID: hex.EncodeToString(raw), Status: "queued", Stage: "准备导入", Total: len(request.Departments), Results: []DepartmentResult{}}
	item := &entry{owner: owner, requestID: request.RequestID, job: job}
	if err := m.persist(item, job); err != nil {
		return Job{}, fmt.Errorf("无法保存导入任务记录，未执行导入")
	}
	m.jobs[job.ID] = item
	m.running++
	go func() {
		m.run(item, request, api, check)
		m.mu.Lock()
		m.running--
		m.mu.Unlock()
	}()
	return job, nil
}
func (m *Manager) run(item *entry, request Request, api API, check func(context.Context) error) {
	ctx, cancel := context.WithTimeout(context.Background(), 24*time.Hour)
	defer cancel()
	update := func(fn func(*Job)) {
		item.mu.Lock()
		fn(&item.job)
		copy := item.job
		copy.Results = append([]DepartmentResult(nil), item.job.Results...)
		copy.PackageResults = append([]PackageResult(nil), item.job.PackageResults...)
		item.mu.Unlock()
		_ = m.persist(item, copy)
	}
	finishError := func(err error) {
		update(func(job *Job) {
			job.Status = "failed"
			job.Error = err.Error()
			job.Stage = "任务停止"
			job.FinishedAt = time.Now()
		})
	}
	update(func(job *Job) { job.Status = "running"; job.Stage = "核对科室及过滤停用产品" })
	departments, err := m.Source.Departments(ctx)
	if err != nil {
		finishError(fmt.Errorf("读取科室目录失败"))
		return
	}
	allowed := map[string]Department{}
	for _, department := range departments {
		allowed[department.ID] = department
	}
	chosen := []Department{}
	seen := map[string]bool{}
	for _, id := range request.Departments {
		if seen[id] {
			continue
		}
		department, ok := allowed[id]
		if !ok {
			finishError(fmt.Errorf("所选科室不存在或已停用，请重新选择"))
			return
		}
		seen[id] = true
		chosen = append(chosen, department)
	}
	update(func(job *Job) { job.Total = len(chosen) })
	preparation, err := m.Source.Prepare(ctx, request.Products)
	if err != nil {
		finishError(fmt.Errorf("导入准备失败：%v", err))
		return
	}
	update(func(job *Job) {
		job.Eligible = len(preparation.Goods)
		job.Disabled = preparation.Disabled
		job.Missing = preparation.Missing
		job.Stage = "读取原站产品候选数据"
	})
	if len(preparation.Goods) == 0 {
		finishError(fmt.Errorf("过滤停用或失效产品后，没有可导入产品"))
		return
	}
	if err = check(ctx); err != nil {
		finishError(err)
		return
	}
	dtos, err := hydrate(ctx, api, preparation.Goods)
	if err != nil {
		finishError(err)
		return
	}
	for _, good := range preparation.Goods {
		if text(dtos[good.ID]["purMode"]) != good.PurMode {
			finishError(fmt.Errorf("产品 %s 属性已变化，请刷新后重试", good.SPDID))
			return
		}
	}
	engine := Engine{Source: m.Source, API: api, Check: check}
	packageSource, packageEnabled := m.Source.(PackageSource)
	lowGoods := []Good{}
	if packageEnabled {
		for _, good := range preparation.Goods {
			if good.PurMode == "10" {
				lowGoods = append(lowGoods, good)
			}
		}
	}
	deptWeight := 100
	if len(lowGoods) > 0 {
		deptWeight = 80
	}
	update(func(job *Job) { job.PackageTotal = len(lowGoods) })
	for i, department := range chosen {
		if err = check(ctx); err != nil {
			finishError(err)
			return
		}
		update(func(job *Job) { job.CurrentDepartment = department.Name })
		result := engine.Department(ctx, department, preparation, dtos, func(stage string, fraction int) {
			update(func(job *Job) { job.Stage = stage; job.Percent = (i*100 + fraction) * deptWeight / (len(chosen) * 100) })
		})
		update(func(job *Job) {
			job.Results = append(job.Results, result)
			job.Completed++
			job.Percent = job.Completed * deptWeight / job.Total
		})
	}
	if len(lowGoods) > 0 {
		if err = check(ctx); err != nil {
			finishError(err)
			return
		}
	}
	for i, good := range lowGoods {
		if err = ctx.Err(); err != nil {
			finishError(err)
			return
		}
		update(func(job *Job) { job.CurrentDepartment = ""; job.Stage = "设置低值单元包 " + good.SPDID })
		result := configurePackage(ctx, packageSource, api, good, preparation.Target.ID, request.Package)
		update(func(job *Job) {
			job.PackageResults = append(job.PackageResults, result)
			job.PackageCompleted++
			job.Percent = 80 + (i+1)*20/len(lowGoods)
		})
		if result.AuthFailed {
			finishError(fmt.Errorf("SPD 登录失效，单元包设置停止"))
			return
		}
	}
	update(func(job *Job) {
		job.Status = "completed"
		job.Stage = "全部科室处理完成"
		job.Percent = 100
		job.FinishedAt = time.Now()
	})
}
