# SPD 辅助工作平台

Copyright (C) 2026 lyl2016

本项目采用 GNU GPL 第 3 版许可，详见 [LICENSE](LICENSE)。第三方组件按其各自的许可证授权，详见相应的许可证文件。

独立的 Go 前后端服务，使用内嵌 HTML/CSS/JavaScript，无 Node.js 运行依赖。数据库使用 go-sql-driver/mysql；XLSX 导出使用标准库生成。原 SPD 系统保持独立，后续功能通过服务端逐项接入。

## 快速启动

源码开发需要 Go 1.24 或更高版本。首次在 Windows 上运行时，从示例配置开始：

```powershell
Copy-Item config.example.json config.json
# 编辑 config.json，填写实际的 SPD 地址和 MySQL 只读连接信息
go run . -config config.json
```

打开 <http://localhost:8080>，使用 SPD 账号登录。也可以编译后运行：

```powershell
go build -o bin/spdhelper.exe .
./bin/spdhelper.exe -config config.json
```

使用 Release 部署时，将对应平台的可执行文件和配置放到部署机器上。Linux x64 首次运行前执行 `chmod +x spdhelper-linux-amd64`
。配置文件可以用绝对路径指定，`server.data_dir` 的相对路径以配置文件所在目录为基准。

## 页面模块

以下顺序与页面顶部导航一致。完整操作及实现说明见 [功能文档索引](docs/README.md)。

### 工作台

| 分组     | 页面                                        | 功能                                                                                   |
|----------|---------------------------------------------|----------------------------------------------------------------------------------------|
| 工作空间 | [工作台概览](docs/workbench/overview.md)    | 查看模块入口与收藏夹。概览固定在首个标签，其他标签可关闭、拖动或收藏。收藏按账号保存。 |
| 工作空间 | [SPD内网](docs/workbench/spd-intranet.md)   | 在工作台标签中打开原版 SPD 内网页面，复用当前账号的原站登录状态。                      |
| 工作空间 | [SPD供应商](docs/workbench/spd-supplier.md) | 在工作台标签中打开供应商平台。首次使用需要输入供应商账号、密码和图形验证码。           |

### 物资管理

| 分组       | 页面                                                    | 功能                                                                                                                                                                                                                             |
|------------|---------------------------------------------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 医疗耗材   | [耗材维护](docs/materials/material-maintenance.md)      | 按耗材档案和业务状态组合筛选，支持 Excel 匹配、查看变更记录、批量变更和科室导入。导出时有勾选则导出所选行，否则导出当前筛选结果。[批量变更](docs/materials/material-change.md) · [科室导入](docs/materials/department-import.md) |
| 医疗耗材   | [产品变更单管理](docs/materials/change-bills.md)        | 查询、查看与处理产品变更单。                                                                                                                                                                                                     |
| 医疗耗材   | [产品变更明细](docs/materials/change-details.md)        | 按产品和生效时间查询变更明细，支持服务端分页与全量结果导出。                                                                                                                                                                     |
| 三级库管理 | [三级库库存查询](docs/materials/level-stock.md)         | 按科室及物资 ID 查询并汇总三级库库存数量。                                                                                                                                                                                       |
| 三级库管理 | [三级库平账](docs/materials/level-adjustment.md)        | 查询并核对库存，支持手工调整或按效期减除。提交时复核库存及版本，再调用 SPD 接口生成平库单。[查询 SQL](internal/server/level_adjust.sql)                                                                                          |
| 后勤物资   | [后勤物资目录](docs/materials/logistics-catalog.md)     | 按分类、供应商与启用状态筛选，按供应商关联展示报价。支持手工新增、编辑以及 Excel 预览后逐行导入。编辑中的供应商报价及默认关联随提交统一保存。                                                                                    |
| 后勤物资   | [后勤供应商管理](docs/materials/logistics-suppliers.md) | 查询、新增、启用和停用后勤供应商。重名检查包含已停用的后勤供应商。                                                                                                                                                               |

### 采购管理

| 分组     | 页面                                                   | 功能                                                                             |
|----------|--------------------------------------------------------|----------------------------------------------------------------------------------|
| 采购业务 | [采购单管理](docs/procurement/purchase-orders.md)      | 查询采购单及明细，查看采购截止日期，并按可用状态关闭整单或高值明细。             |
| 采购业务 | [批量停采](docs/procurement/bulk-stop.md)              | 菜单入口待开发。耗材维护页可对已勾选的记录执行批量停采。                         |
| 采购业务 | [关闭在途采购单](docs/procurement/close-in-transit.md) | 菜单入口待开发。可从产品变更单详情关闭在途记录，也可从采购单管理处理单张采购单。 |

### 高值管理

| 分组       | 页面                                                    | 功能                                                                                                      |
|------------|---------------------------------------------------------|-----------------------------------------------------------------------------------------------------------|
| 追溯与消耗 | [EPC 追溯](docs/high-value/epc-trace.md)                | 支持手工输入、Excel 导入、图片识码和手机扫码，查看耗材及流转节点。[手机扫码接口](#epc-追溯与手机扫码接口) |
| 追溯与消耗 | [高值异常查询](docs/high-value/cabinet-exceptions.md)   | 查询高值柜异常领用记录，并从结果打开 EPC 追溯详情。                                                       |
| 追溯与消耗 | [批量补消耗](docs/high-value/bulk-consumption.md)       | 匹配高值耗材库存，按病人及科室分组提交补消耗。                                                            |
| 价表管理   | [EPC 价表激活](docs/high-value/epc-price-activation.md) | 菜单入口待开发。                                                                                          |

### 报表中心

| 分组           | 页面                                                       | 查询与导出                                                                                                    |
|----------------|------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------|
| 消耗报表       | [消耗查询汇总表](docs/reports/consumption-summary.md)      | 按科室和产品汇总结算数量与金额。支持选择上个完整财务月（11 日至次月 10 日），可导出当前可见列的全部匹配结果。 |
| 消耗报表       | [消耗查询明细表](docs/reports/consumption-detail.md)       | 可分别筛选库存科室与计费科室。明细分页读取，导出时分批查询并显示进度。                                        |
| 耗材入出库报表 | [入库明细表](docs/reports/stock-in.md)                     | 按记账日期、目标科室、耗材、供应商和厂家查询入库明细，支持分页和 XLSX 导出。                                  |
| 耗材入出库报表 | [出库明细表](docs/reports/stock-out.md)                    | 使用相同筛选维度查询出库明细，支持分页和 XLSX 导出。                                                          |
| 专项报表       | [后勤报表](docs/reports/logistics.md)                      | 按实入、实出及单据类型查询后勤流水。可导出明细，或按科室、产品、单价和供应商合并导出汇总。                    |
| 专项报表       | [物资入库分类汇总三](docs/reports/stock-classification.md) | 按结算月份查询，按供应商汇总物资分类金额，支持导出。                                                          |

### 系统工具

| 分组     | 页面                                            | 功能                                                              |
|----------|-------------------------------------------------|-------------------------------------------------------------------|
| 基础工具 | [科室管理](docs/system/departments.md)          | 查询、新增、编辑科室资料。                                        |
| 基础工具 | [科室人员管理](docs/system/department-staff.md) | 按科室查询人员，并执行密码重置等维护操作。                        |
| 基础工具 | [定时任务](docs/system/scheduled-tasks.md)      | 信息员可管理耗材全量更新、院区产品一键导入及调价单失败告警。      |
| 基础工具 | [RFID 与二维码](docs/system/rfid-qr.md)         | 菜单入口待开发。                                                  |
| 权限管理 | [用户角色管理](docs/system/user-roles.md)       | 按科室查询用户，批量分配或回收角色。                              |
| 权限管理 | [角色权限分配](docs/system/role-permissions.md) | 维护角色及其菜单和功能权限。                                      |
| 接口协同 | [SPC 接口重推](docs/system/spc-retry.md)        | 菜单入口待开发。                                                  |
| 接口协同 | [HIS 价表维护](docs/system/his-price-list.md)   | 菜单入口待开发。                                                  |
| 接口协同 | [SPD / HRP 接口](docs/system/spd-hrp-soap.md)   | 查看接口说明与字段映射，使用配置的地址发起 SPD 和 HRP SOAP 调用。 |

## 配置与运行数据

以 [config.example.json](config.example.json) 为模板。部署时按实际环境填写地址和账号。

| 配置项                               | 用途                                                                       |
|--------------------------------------|----------------------------------------------------------------------------|
| `server.listen`                      | 默认 `:8080`。其他设备使用部署机器的地址和监听端口。                       |
| `server.cookie_secure`               | 通过 HTTPS 部署时设为 `true`。                                             |
| `server.session_hours`               | 本服务会话有效期，默认 168 小时。                                          |
| `server.data_dir`                    | 加密会话、账号凭据、密钥和本地 SQLite 数据的存放目录，重启或升级时应保留。 |
| `spd`                                | 原站基础地址、登录及会话校验接口、超时、鉴权失败码和中心科室配置。         |
| `database`                           | MySQL 只读连接，以及查询和导出的超时与行数限制。                           |
| `supplier_account`                   | 可选的供应商自动重登凭据。账号匹配且上游业务请求返回 HTTP 401 时使用。     |
| `soap.spd_wsdl_url` / `soap.hrp_url` | SPD / HRP 接口页面使用的服务地址。                                         |
| `github_repository_url`              | 用于检查更新的公开 GitHub 仓库地址。                                       |
| `bark_url` / `bark_icon_url`         | Bark 推送地址和接收设备可访问的图标 URL。通知分组为 `SPD`。                |
| `test_account`                       | 本机测试账号记录，应用不会自动使用。                                       |

信息员可以在部署机器上通过回环地址登录，从顶部配置入口修改表单或原始 JSON。直接修改磁盘上的配置文件后，重启应用以读取新配置。

服务端加密保存原站会话及用于重新登录的账号凭据。收到明确的原站鉴权失败时，会尝试刷新登录状态并重试一次。本服务会话按自身有效期管理。保留数据目录时应同时保留密钥和密文，
`config.json` 和 `data/` 均应留在部署环境。

### 定时任务与 Bark 通知

- 耗材全量更新默认每 30 分钟刷新，院区产品一键导入默认关闭。启用导入前，请先使用目标院区的 SPD 账号登录一次。两项任务可以在任务详情中设置
  Bark 通知。
- 调价单失败告警在启动时检查，此后每分钟查询一次。首次成功查询记录已有生效失败单，后续合并通知新发现的失败单。未配置 Bark
  地址或推送失败时，待发送记录会保留以便重试。
- 任务设置与告警记录保存在数据目录的 `scheduled-tasks.sqlite`。

## 版本与发布

版本以 [internal/version/version.go](internal/version/version.go) 中的 `Current` 为准。界面显示为 `V主版本.次版本.小版本`
，也可传入 `-version` 查看。GitHub Release 标签使用小写 `v`，版本号与源码一致。

1. 在 `dev` 分支开发、提交和推送。发版前在 `dev` 更新源码版本并验证。
2. 将 `dev` 合并到 `main` 并推送。GitHub Actions 读取源码版本，执行测试、构建并发布 Release。手动运行
   `Build and publish Release` 时选择 `main`。
3. Release 提供 `spdhelper-windows-amd64.exe` 和 `spdhelper-linux-amd64`。

配置公开仓库地址并重启服务后，信息员可从界面检查更新。编译版支持校验下载并替换程序，更新后沿用原启动参数及工作目录。启动失败时尝试恢复旧程序。更新需要程序目录的写入权限，排查时可查看该目录下
`.spdhelper-update-*` 中的 `update.log`。

## 开发布局

| 路径                                    | 内容                                                                                             |
|-----------------------------------------|--------------------------------------------------------------------------------------------------|
| `main.go`                               | 启动参数、HTTP 服务和进程生命周期。                                                              |
| `web/`                                  | 内嵌前端。菜单定义在 `web/app.js`，科室选择复用 `web/pickers.js` 中的 `createDepartmentPicker`。 |
| `internal/server/`                      | HTTP 路由、业务处理、报表查询及定时任务。                                                        |
| `internal/config/`、`internal/session/` | 配置解析、会话与凭据持久化。                                                                     |
| `internal/spd/`                         | 原站客户端、鉴权及浏览器会话集成。                                                               |
| `internal/materials/`、`internal/xlsx/` | 耗材查询与 XLSX 写入。                                                                           |
| `internal/update/`、`internal/version/` | 在线更新与版本信息。                                                                             |
| `docs/`                                 | 业务功能与接口资料。[接口目录](docs/references/api-catalog.md)                                   |

`GET /healthz` 用于检查本服务是否存活。开发验证可运行 `go test ./...`、`go vet ./...` 和 `go build .`。

## EPC 追溯与手机扫码接口

使用方法见 [EPC 追溯](docs/high-value/epc-trace.md)
，手机端请求与响应见 [手机扫码接口](docs/high-value/epc-mobile-api.md)。
