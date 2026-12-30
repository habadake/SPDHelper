# SPD 辅助工作平台

Copyright (C) 2026 lyl2016

本项目采用 GNU GPL 第 3 版许可，详见 [LICENSE](LICENSE)。第三方组件按其各自的许可证授权，详见相应的许可证文件。

独立的 Go 前后端服务，使用内嵌 HTML/CSS/JavaScript，无 Node.js 运行依赖。数据库使用 go-sql-driver/mysql；XLSX 导出使用标准库生成。原 SPD 系统保持独立，后续功能通过服务端逐项接入。

## 启动

```powershell
go run . -config config.json
```

访问 **http://localhost:8080**。当前工作目录中的 `config.json` 已配置用户提供的原站地址、数据库只读账号和测试账号。登录页手动输入 SPD 账号密码，不预填凭据。

在其他环境首次部署：

```powershell
Copy-Item config.example.json config.json
# 编辑 config.json 中的账号与配置
go build -o bin/spdhelper.exe .
./bin/spdhelper.exe -config config.json
```

Go 1.24 或更高版本；前端资源编译进可执行文件。可执行文件、配置文件及 data 目录即可部署，配置路径可使用绝对路径，data_dir 相对于配置文件目录解析。

## 版本与在线更新

左侧导航底部显示当前版本及“检查更新”。项目所有者指定版本号，记录在 `internal/version/version.go` 的 `Current` 中。命令行可通过
`spdhelper.exe -version` 查看版本。

在 `config.json` 中填写公开 GitHub 仓库地址并重启服务即可启用检查：

```json
"github_repository_url": "https://github.com/owner/repo"
```

GitHub Actions 在推送 `main` 分支时自动读取源码版本，执行测试并编译发布正式 Release，也可在 Actions 页面手动运行 `Build and publish Release`。标签与代码中的版本一致，例如 `v1.1.0`。已发布的版本会跳过，发布新版本前按开发约定修改 `internal/version/version.go`。

Release 包含两个可执行文件：

- Windows x64：`spdhelper-windows-amd64.exe`
- Linux x64：`spdhelper-linux-amd64`

Linux 首次运行前使用 `chmod +x spdhelper-linux-amd64` 赋予执行权限。更新器通过 GitHub Releases API 检查正式版本和平台文件，使用 GitHub 提供的 SHA256 摘要校验下载。公开仓库无需令牌。配置留空时，仅显示当前版本；调试运行可检查版本，正式编译程序支持更新安装。

登录后点击“检查更新”，确认“更新并重启”后，服务下载、校验、退出并由独立更新进程替换程序，沿用原启动参数及工作目录。新程序确认监听成功且版本匹配后，浏览器自动刷新。启动失败时尝试恢复旧程序并重启。可执行文件目录内的 `.spdhelper-update-*` 子目录保存旧程序和 update.log，对更新失败进行排查时可查看。运行服务的账号需要对程序目录具有写权限。

## Bark 通知告警

在配置文件或配置编辑器中填写 `bark_url`（例如 `https://api.day.app/设备密钥`）。留空时无法推送，调价单失败告警会保留待发送记录。
启用时同时填写 `bark_icon_url`，使用接收设备能访问的绝对图片 URL，例如 `https://spd.example.com/favicon.png`。
通知分组为 `SPD`。

耗材全量更新和院区产品一键导入可在任务详情中勾选「启用 Bark
通知」并选择通知等级，设置会自动保存。每次定时执行结束后，推送标题使用任务标题，正文使用执行结果，例如「刷新成功」「已提交」或「执行失败」。

**调价单失败告警**和该任务的 Bark 通知始终启用。信息员只能调整通知等级，默认为「普通」。启动时立即检查，此后每分钟检查一次。

- 原版 `#/applyMgr/adjustMgr` 通过 `/spdHERPService/adjustPriceMain/listByPage` 查询主单。两套审核字典都将 `60`
  定义为「生效失败」。助手只读查询 `adjust_price_main` 中 `status = 60` 的单号 `id`，不把驳回、同步标志或商品明细日志作为失败依据。
- 每个数据目录按数据库地址、端口和库名分别保存记录。首次成功查询只记录已有失败单。之后同一次检查发现的新失败单合并推送「调价单生效失败」，正文包含数量和单号。持续失败和服务重启不会重复提醒。检测到单据离开失败状态后，再次失败会重新告警。
- 告警记录保存在 `scheduled-tasks.sqlite`。未配置 Bark 地址或推送失败时，任务状态显示原因，待发送单号在下次成功查询时重试。正常轮询和查询异常都不会发送调价单失败通知。

## 已实现

- 极简登录页：用户名、密码、登录按钮，失败时展示错误。
- 按附件 `reference/login.py` 实现 salt / randomCode → SHA256(password + salt) → 登录。
- 保存完整登录 JSON、X-US tag、原站 Cookie（含路径与过期属性）；每次 SPD 调用重新生成 `X-AUTHORITY = Base64("," + 毫秒时间戳)`，携带 X-APP-CODE。
- 浏览器持久 Cookie 保存随机会话 ID，HttpOnly + SameSite=Lax；服务端以 AES-GCM 加密保存鉴权信息，支持进程重启后恢复。密码和计算出的登录 hash 不写入会话。
- 每次进入页面和前台每 5 分钟调用 `/api/auth/me`，服务端实际访问 SPD 科室列表验证鉴权。HTTP 401/403、302/303 和配置中的业务鉴权失败码使会话失效并返回登录。网络或无法识别的响应返回 502，保留会话并允许重试。
- 顶部大菜单、左侧可展开子菜单、右上角当前登录账号、退出登录。
- **报表中心 → 消耗查询汇总表** 直接查询只读数据库。默认从上月同日至今天，点“上个完整财务月”可切换到最近已结束的 11 日至次月 10 日。科室支持多选，产品 ID、当前名称、规格和厂家支持模糊查询。勾选“锁定”可保持筛选区展开。
  - 报表沿用原版单品汇总表 18 的科室归属、结算数量和金额，按科室、产品 ID 升序排列。名称、规格、厂家和医保编码取当前耗材档案。带量按消耗记录的合同判断。导出当前可见列的全部结果，文件名为 `SPD消耗汇总表_yyyyMMdd_HHiiss.xlsx`。
- **报表中心 → 消耗查询明细表** 直接查询只读数据库，按计费科室、产品 ID 数值升序排列。库存科室和计费科室可以分别多选。产品名称和规格取消耗时的记录，厂家、收费状态和医保编码取当前耗材档案。退库追溯原计费记录，未登记的病案号、病人姓名留空。
  - 服务器按消耗时间分批读取排序所需的记录标识，每次最多 500 条。每个登录会话保留最近一次查询的索引 30 分钟。翻页和导出使用该索引，修改条件后请重新查询。
  - 导出全部匹配明细的可见列，每批最多 500 条，显示已读取条数及百分比，超过 Excel 单表行数时自动分表。文件名为 `SPD消耗明细表_yyyyMMdd_HHiiss.xlsx`。原版 RPX 执行的 SQL 保存在 `reference/RPX报表SQL/消耗查询汇总表hy.sql`。
- **报表中心 → 耗材入出库报表 → 入库明细表 / 出库明细表** 按记账日期、目标科室、耗材 ID / 名称 / 规格、供应商、厂家查询，数据库分页，每页最多 500 条，按每日结果条数定位所需页，查询有效期 30 分钟。按单据、耗材、批号、效期及单价等汇总实际数量和金额，高值唯一码以中文逗号连接。导出全部结果，按记账日期分批查询并显示进度。原版抓取的查询 SQL 保存于 `reference/原版查询SQL/耗材入库.sql` 和 `reference/原版查询SQL/耗材出库.sql`。
- **物资管理 → 后勤物资 → 后勤物资目录** 按供应商关联分行展示，单价取对应供应商的采购单价，绿色“默认”章标记默认供应商。未关联供应商的物资也会显示。可按编号、名称或规格模糊搜索，并按后勤供应商、分类和启用状态即时筛选。上级分类包含下级物资。点击“刷新”重新读取目录。启用、停用作用于整个物资，“移除供应商”只解除当前行的关联，均需确认。
- 点击“编辑”可修改分类、名称、规格、单位、品牌和备注，并维护该物资的全部供应商和报价。选择供应商并填写报价后可点“添加”继续录入，也可直接提交。弹窗内的删除、改价和设置默认供应商随“提交”统一保存，取消会放弃本次修改。
- **物资管理 → 后勤物资 → 后勤供应商管理** 展示全部后勤供应商。点击表格右上角的“新增”，填写供应商名称即可新增，默认启用。重名检查仅限后勤供应商，包含已停用的记录。每行可点击“启用”或“停用”，确认后更新状态。
- **报表中心 → 后勤报表** 支持按实入/实出、单据类型、日期、科室、供应商、单号和产品信息查询。默认从上月同日至今天，包含首尾两天。科室支持搜索和多选，沿用原版统计口径，选科室时只查该批科室的领用出库（含无请领）。供应商下拉框只列出启用的后勤供应商。点击“查询”后，所有流水按审核时间倒序展示，审核时间为空时取填单时间。退货和退还的数量、金额为负，单价取批次入库价。翻页使用当前标签页内存中的结果，关闭标签页后释放。
  - “导出”保留明细。“导出汇总”按科室、产品 ID、单价、供应商合并全部查询结果，分别累加数量和金额，退货和退还按负数抵扣。汇总表沿用当前可见字段的顺序，去掉单号、类型和出入库时间。隐藏分组字段不会改变分组方式。
- **工作台 → SPD供应商** 在独立标签页打开供应商原站。首次使用请填写供应商账号、密码和图形验证码。助手在当前会话内加密保存供应商登录状态，详情见 [供应商登录与接口鉴权记录](docs/SPD-SUPPLIER.md)。
- **物资管理 → 耗材维护** 首次加载全量耗材并按账号缓存在浏览器，常规筛选和分页在本地执行。点击“匹配表格”，选择含“物资ID”列的
  `.xlsx` 或 `.xls` 文件，即可从服务端最新的全量快照中筛选对应耗材。服务默认每 30
  分钟更新一次全量快照。详见 [耗材维护说明](docs/MATERIAL-SEARCH.md)。
- **系统工具 → 基础工具 → 定时任务** 由信息员管理耗材全量更新、院区产品一键导入和调价单失败告警。新安装默认每 30
  分钟更新快照，导入默认关闭。启用导入前，请先用目标院区的 SPD
  账号登录一次助手。前两项修改执行设置后重新计时，停用不打断正在执行的任务。仅修改通知等级不影响执行时间。
  设置保存在数据目录的 `scheduled-tasks.sqlite`。首次升级会迁移原刷新间隔到两项任务，有旧导入账号时保留账号并启用导入，随后移除配置文件中的旧字段。切换数据目录时加载对应目录的任务设置。
- 退出撤销本服务会话，旧 Cookie 无法重放；不调用未知的原站退出接口。
- **批量导入科室与货位维护**：表格勾选后可打开科室多选弹窗，按原站接口逐科室导入、设置 SPD运营中心请购目标，并按产品类型维护普通/高值货位。显示进度和结果明细，结束后原生弹窗提示。详见 [科室导入说明](docs/DEPARTMENT-IMPORT.md)。
- **物资管理 → 三级库管理 → 三级库平账** 使用可输入搜索的科室下拉框，支持按物资
  ID、名称或规格模糊查询，以及按库存是否为零筛选。每次查询从数据库一次载入匹配明细，浏览器内分页并保留跨页勾选和调整内容。可手动核对库存或按效期减除，提交前从数据库重新核对库存和版本，再调用原站生成平库单的接口。
    - 原版页面模块 `oZBU` 通过 `listGoodsLevel` 按医院、科室、关键字和库存状态读取单号明细。SPD Helper 查询以
      `hos_stockpile_level` 为主表，按医院和科室限制范围，关联 `hos_goods_info` 补充物资信息，SQL
      见 [三级库平账查询](internal/server/level_adjust.sql)。

## 配置

| 配置                                 | 用途                                                                                               |
|--------------------------------------|----------------------------------------------------------------------------------------------------|
| server.listen                        | 默认 `:8080`，内网可通过部署机器 IP 访问                                                           |
| server.cookie_secure                 | HTTP 内网为 false；使用 HTTPS 部署时改为 true                                                      |
| server.session_hours                 | 默认 168 小时，为固定会话有效期，SPD 鉴权到期时自动重新登录；本服务会话仍按固定期限有效            |
| server.data_dir                      | 加密会话、账号凭据与密钥存放位置；重启时需保留                                                     |
| spd.base_url                         | 原站基础地址，当前为 `http://192.168.31.1:58081`                                                   |
| spd.check_path / login_path          | Python 已提供的登录接口                                                                            |
| spd.validate_path / validate_method  | 当前使用附件提供的科室查询接口验证 token                                                           |
| spd.auth_failure_codes               | 原站 JSON 的 code/status 中代表鉴权失败的值，支持数字或字符串                                      |
| supplier_account.username / password | 供应商平台重登账号和密码。仅在该账号已登录且业务接口返回 HTTP 401 时使用。两项留空可关闭自动重登。 |
| database                             | MySQL 只读连接配置，主机 192.168.31.1、端口 58083、库名 spd，已完成真实查询验证                    |
| database.query_timeout_seconds       | 单次分页查询超时，默认 45 秒                                                                       |
| database.export_timeout_seconds      | 全量快照及数据库导出查询超时，默认 120 秒                                                          |
| database.max_export_rows             | 单次导出记录上限，默认 50000，超出时要求缩小筛选范围，不会静默截断                                 |
| test_account                         | 记录测试凭据，程序不自动使用。可在本机配置编辑器中查看和修改                                       |

在部署机器上通过 `localhost` 或回环地址登录，点击顶部 🐄🐎 即可用表单配置，也可以展开“编辑原始 JSON”。通过弹窗保存后应用会重载配置，修改监听地址时浏览器会打开新地址。直接在磁盘上编辑的配置会在下次服务启动时读取。快照和刷新查询使用只读事务，本地分页条数为 20 / 50 / 100 / 200。数据库或原站切换时，其他浏览器可在耗材维护中执行全量刷新。附件中的 HIS Oracle、SOAP 等地址不等同于 SPD 原站地址。

`config.json`、`data/`、`reference/` 已加入 `.gitignore`。配置和原始附件含凭据，不应公开。Windows 上请将这些目录的 NTFS 访问权限限制为运行服务的账户；Go 文件权限参数不代替 Windows ACL。data 中密钥与密文需一起保留；删除密钥会使现有会话不可恢复。

## 结构与扩展

```text
main.go             启动与服务生命周期
internal/config/    JSON 配置与校验
internal/spd/       SPD 登录、鉴权与统一 API 客户端
internal/session/   加密、持久化、撤销会话
internal/materials/ 耗材筛选、分页查询、原始 SQL
internal/xlsx/      XLSX 文件生成
internal/server/    本服务 HTTP API 与鉴权恢复
web/                内嵌前端和菜单入口
docs/               附件 API / 脚本清单
reference/          原始附件备份与提取的 Python / SQL，仅作参考
```

本服务接口：`POST /api/auth/login`（JSON username/password）、`GET /api/auth/me`、`POST /api/auth/logout`、`GET /api/materials/snapshot`、`GET /api/materials/suppliers`、`POST /api/materials/export-local`、`GET /healthz`（仅检查本服务存活）。原数据库分页与导出接口保留兼容。耗材接口会实际验证 SPD 登录状态，前端不接收 tag、原站 Cookie 或完整登录返回。

后续业务接口应通过 `internal/spd.Client.DoJSON` 调用，并复用会话校验；当前不提供任意路径代理。菜单定义位于 `web/app.js` 的 `modules`。

## 验证与待联调

```powershell
go test ./...
go vet ./...
go build -o bin/spdhelper.exe .
```

测试覆盖登录 hash/rcode、原站 Cookie、动态鉴权头、Cookie 属性、会话加密持久化、重启恢复、网络故障保留会话、鉴权失败撤销与旧 Cookie 重放拒绝、跨站请求拒绝、配置/参考文件不可通过 HTTP 读取。

2026-12-25 已完成真实 SPD 测试账号登录、会话验证、数据库分页及 ID 精确查询联调；当时全部查询共 46958 条记录、26 列。页面按蓝色顶部主菜单与左侧子菜单布局实现，原站外观尚未逐项比对。附件未提供完整的鉴权失败 JSON 约定：当前支持配置失败码，科室验证成功要求存在非 null 的 data，若存在 code/status 仅接受 0/1/200/true。未确认的响应作为上游异常处理，避免误判为已登录。当前用户名显示登录账号。

## EPC 追溯与手机扫码接口

打开「高值管理 / EPC 追溯」，可输入一个或多个 EPC，或导入本地 XLS/XLSX（各工作表中名称包含 EPC、唯一码、高值码的列），也可拖放图片识别其中的多个条码或二维码。输入统一清洗为大写 E 加 15 位数字，重复或无效记录不会发起追溯请求。手机扫码提交后页面自动查询。

1. 电脑登录 SPDHelper，打开 EPC 追溯，点击「手机扫码接入」获取提交地址和 Bearer 凭证。手机应当访问部署机器的局域网 IP 及监听端口（例如 `http://192.168.1.20:8080`），而非电脑自身的 localhost。
2. 手机识别后向 `POST /api/epc/scan` 发送 JSON，携带页面显示的凭证。

```http
POST /api/epc/scan HTTP/1.1
Host: 192.168.1.20:8080
Authorization: Bearer <页面显示的凭证>
Content-Type: application/json

{"epc":"E123456789012345"}
```

也支持一次提交多个码，例如 `{"epcs":["E123456789012345","e123456789012346"]}`。成功响应示例 `{"accepted":2,"epcs":["E123456789012345","E123456789012346"]}`。accepted 为新进入等待队列的有效码数，重复或格式无效的码会被忽略。HTTP 401 表示接收凭证无效，429 表示等待队列已满。TOKEN 按登录账号持久化，永久有效，退出登录、关闭页面或重启服务均不会改变 TOKEN。手机可以在电脑页面关闭时提交；等待队列会持久保存，登录同一账号并打开 EPC 追溯页面后自动查询。点击「重新生成 TOKEN」会随机生成新凭证，旧凭证立即失效。

手机扫码接口只接收 EPC。电脑页面使用自己的登录会话查询 SPD 原始追溯接口并显示结果。TOKEN 和待接收 EPC 保存在服务数据目录的 epc-mobile.sqlite 文件中。


### 单码扫码的追溯返回值

仍使用 `POST /api/epc/scan`，请求头与 TOKEN 保持一致。单个有效 EPC（清洗、去重后只剩一个）会立即查询 SPD，并在原来 `accepted`、`epcs` 的基础上增加 `trace`。即使该 EPC 已在等待队列中，重复扫码仍返回最新追溯详情，此时 `accepted` 可以为 0。批量提交多个有效 EPC 时保持原有入队响应，不返回 `trace`。

成功响应示例（数据仅供接口开发演示）：

```json
{
  "accepted": 1,
  "epcs": ["E123456789012345"],
  "trace": {
    "success": true,
    "epc": "E123456789012345",
    "status": "已消耗",
    "warehouse": "手术库房",
    "stock_department": "库存科室",
    "billing_department": "计费科室",
    "execution_department": "",
    "ordering_department": "",
    "his_department": "",
    "material_id": "3194801",
    "material_name": "示例耗材",
    "specification": "规格",
    "manufacturer": "示例厂家",
    "price": "125.50",
    "price_source": "trace",
    "consumption_time": "2026-12-26 09:30:00",
    "patient_name": "示例患者",
    "patient_id": "123456",
    "inpatient_number": "123456",
    "goods_code": "",
    "batch_code": "",
    "batch_id": "",
    "nodes": [
      {
        "sequence": 1,
        "row_number": "1",
        "type": "采购",
        "bill_id": "B001",
        "filler_name": "制单人",
        "auditor": "",
        "time": "2026-12-25 10:00:00",
        "in_department": "库房",
        "out_department": "",
        "in_organization": "",
        "out_organization": "",
        "invoice_code": "",
        "invoice_number": "",
        "invoice_date": ""
      }
    ]
  }
}
```

- `status` 为 SPD 消耗状态，例如已消耗、未消耗、已退货。
- `warehouse` 为所在库房，`stock_department` 为库存科室，`billing_department` 为计费科室。
- `material_id` 为耗材数字 ID，`price` 为字符串（保留价格精度）。`price_source` 为 trace 时价格来自追溯响应，为 catalog 时来自当前耗材目录。
- `nodes` 按 SPD 返回顺序排列，`sequence` 为整数序号。其余节点字段均为字符串；缺失字段为空字符串，没有节点时为 []。

手机 TOKEN 本身永久有效；首次登录 SPDHelper 成功后，服务会加密保存该账号原始密码，以便手机单码追溯独立登录 SPD。关闭页面、退出电脑端登录或重启服务不影响手机 TOKEN 的查询能力。原版 Cookie/鉴权过期时自动登录并重试一次。若没有保存过登录凭据或原版密码已变更导致无法重新登录，EPC 仍然进入持久等待队列，HTTP 200 响应中的 `trace.success` 为 false：

```json
{
  "accepted": 1,
  "epcs": ["E123456789012345"],
  "trace": {
    "success": false,
    "epc": "E123456789012345",
    "error_code": "spd_login_required",
    "message": "EPC 已接收，请先使用对应账号登录 SPDHelper 后重试追溯"
  }
}
```

`trace.error_code` 另有 `upstream_unavailable`（SPD 暂不可用）及 `trace_not_found`（未取得追溯数据）。手机端可依据 `trace.success` 展示详情或错误信息；已接受的 EPC 不会因即时追溯失败而丢失。


### SPD 自动重新登录

首次成功登录时，服务将账号与完整原始密码使用现有 AES-GCM 会话密钥进行可逆加密，保存在数据目录的 .credential 文件中，供原版登录协议重新计算带盐哈希使用。密码不会返回给浏览器或手机应用。已登录的旧版本账号需重新登录一次以保存凭据；更改 SPD 密码后使用新密码登录即可更新保存的凭据。

原版 API 返回明确的鉴权失败（HTTP 401/403、登录重定向或配置中的鉴权失败码）时，统一客户端刷新账号的原版 Cookie 和 X-US，随后重试原请求一次。网络异常及其他业务错误保持原有错误处理。SPD 内网页面代理同样支持鉴权刷新及普通 API 请求重试。本服务自己的会话仍遵循配置中的固定有效期，退出登录后旧浏览器 Cookie 无法恢复使用。已绑定的永久手机 TOKEN 可以独立使用该账号保存的凭据进行追溯。

