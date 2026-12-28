# 耗材维护与导出

入口为 **物资管理 → 耗材维护**。

首次进入页面自动从服务端快照加载**全量耗材**，按登录账号保存在浏览器 IndexedDB。再次进入优先使用已有本地缓存。持久缓存不可用时，页面使用内存缓存并显示提示。

点击“清空选择”左侧的“匹配表格”，选择 `.xlsx` 或 `.xls` 文件。程序读取以“物资ID”为列名的工作表，按去重后的数字 ID
在服务端最新的全量快照中精确匹配，显示命中和未匹配的数量。匹配结果包含停用等其他状态的耗材，可继续勾选或导出。点击“清除匹配”恢复常规筛选。

默认筛选为 **启用：是**，其他条件为全部。改变条件、翻页、切换每页条数及重置均立即在本地执行。修改筛选条件或重置会退出表格匹配。

点击“刷新”时从数据库重新读取当前条件范围，并更新浏览器缓存中的对应数据。点击“全量刷新”会立即从数据库更新服务端和浏览器的全量快照。匹配期间点击“刷新”也会执行全量刷新，再按表格
ID 匹配。

“导出当前结果 XLSX”将当前本地筛选的全部匹配行提交给服务端生成文件，不限当前页，也不重新查询数据库。默认上限 50000 条，超过时明确提示缩小范围，不截断。全量缓存不受导出行数上限限制。工作表名为“物资数据”，冻结首行、自动列宽并提供 Excel 自动筛选；编码保持文本、价格保持数值。

## 筛选映射

| 页面项 | 参数名 | SQL 字段 / 口径 |
| --- | --- | --- |
| ID / 名称 / 规格 | keyword | 一个输入框，对显示的 SPD 数字 ID、名称、规格均执行包含匹配，三者为 OR；例如 1259 可匹配 8125903。与其他筛选项仍为 AND 关系 |
| SPD ID（数字） | spd_id | 原 SQL 物资ID：`CAST(SUBSTRING_INDEX(hgi.id, '-', -1) AS SIGNED)`，精确匹配，仅允许非负数字 |
| 名称 | name | hgi.goods_name，包含匹配 |
| 规格 | specification | hgi.goods_gg，包含匹配 |
| 厂家 | manufacturer | hgi.hos_mfrs_name，包含匹配 |
| 注册证 | certificate | prov_goods_info.certificate_code 子查询内 WHERE，包含匹配；有条件时使用 INNER JOIN 保证只返回匹配耗材 |
| 招采子编码 | tender_code | **用户已确认对应 hgi.hit_code**，包含匹配；结果保留原列名“省平台编码” |
| 供应商 | supplier_id | 下拉菜单；hos_collector.prov_id 关联 bas_company_info.id 读取 cname；查询时按 hos_goods_info.prov_id 精确匹配 |
| 是否带量 | volume | 在 hgi 来源条件内使用 EXISTS / NOT EXISTS 判断当前有效、status=20 的带量合同 |
| 是否临采 | temporary | hgi.temp_purchase=1 |
| 是否采购 | purchasable | hgi.can_purchase=1 |
| 启用 | enabled | hgi.flag=1，否包含非 1 和 NULL；旧 stopped 反向条件兼容保留，但不能同时传入 |
| 物资类型 | pur_mode | hgi.pur_mode 精确匹配，10=低值、20=高值、60=试剂，空值为全部 |

状态参数空字符串为全部，yes 为是，no 为否。文本 `%`、`_`、`!` 按普通字符处理；全部用户值均使用预处理参数，不拼入 SQL。

结果严格保留 `reference/导出产品信息.py` 的 26 个字段及顺序：物资ID、HIS编码、省平台编码、启用、带量、采购、临采、名称、规格、物资类型、财务分类、单价、省平台价格、单位、是否收费、供应商、厂家、注册证号、医保编码(27位)、是否十八类、十八类具体项、院内招标时间、录入时间、最后更新时间、曾用HIS编码、备注。

基础 SQL 存于 `internal/materials/query.sql`。名称、规格、厂家、招采编码、供应商和状态条件直接放在 hos_goods_info 来源子查询中，注册证条件放在 prov_goods_info 来源子查询中，不再生成 final_result 后筛选。保留原报表字段、合同有效期及一对多关联口径。响应额外提供与每行对应的 supplier_ids，用于本地按供应商 ID 精确筛选，不增加表格或 XLSX 列数。

## 接口

```text
GET /api/materials/snapshot
GET /api/materials/snapshot?refresh=1
GET /api/materials/snapshot?enabled=yes&purchasable=yes&temporary=no
GET /api/materials/suppliers
POST /api/materials/export-local  JSON: {"rows": [[26 个字符串], ...]}
```

快照返回 columns、rows、supplier_ids、total、fetched_at。rows 每行对应 columns 顺序，以字符串表示，SQL NULL
显示为空。服务启动时加载全量快照，之后按 `server.material_refresh_minutes` 更新，默认每 30
分钟一次。定时刷新失败时继续使用上一份成功快照。无筛选的快照请求复用服务端快照，`refresh=1`
立即重新查询。带筛选条件的范围快照使用单次只读查询，本地每页支持 20、50、100、200 条。

供应商接口返回 `suppliers: [{id, name}]`，按供应商 ID 去重并按名称、ID 排序，默认“全部供应商”。选择后提交 supplier_id，查询和导出直接对 hgi.prov_id 参数化精确筛选，不按供应商名称匹配，结果仍保留原 26 列。旧 supplier 名称参数返回提示刷新页面的 400 响应，避免旧页面静默丢失供应商条件。

页面中的 ID、名称、规格已合并为 keyword 输入框，旧 spd_id / name / specification 参数仅为 API 兼容保留。供应商使用可输入的下拉菜单，输入名称在本地缩小候选范围，选中后按 ID 筛选；支持方向键、回车、Esc 和清空。输入搜索词本身不会触发数据库查询，也不会把未选择的文字当成供应商 ID。

所有接口要求本服务 Cookie 有效，并实时向 SPD 验证会话。数据库快照使用只读事务；本地导出仅验证会话和数据格式，不访问耗材数据库。页面分别显示全量缓存和范围刷新时间。默认连接池最多 6 个连接，单个导出任务执行，超时与导出上限可在 config.json 调整。

数据库失败不会向前端输出驱动详情或凭据；返回 503。无效条件返回 400，鉴权失败返回 401，SPD 暂不可达返回 502，超出导出上限返回 422，有导出任务正在运行返回 429。

## 表格多选与后续菜单接口

表格首列为逐行多选框，表头复选框及“单页全选”控制当前页；“全表全选”选择当前筛选结果的全部行，包含其他页，不包含已被筛选隐藏的缓存行。部分选中时显示半选状态，已选行高亮，并显示已选数量。

翻页、切换每页条数及同页面菜单切换保留选择。改变筛选条件、重置条件、成功刷新数据库数据或退出登录会清空选择，避免索引与刷新后的数据错配。选择操作不访问数据库，不改变“导出当前结果”的现有导出范围。

为后续右键菜单提供 `window.MaterialSelection`：

- `getSelectedRows()` 返回每个选中记录的 index、spd_id、supplier_id、row 数组副本及按列名映射的 values。
- `getSelectedIDs()` 返回去重的 SPD ID，便于后续批量操作避免重复处理同一物资。
- `setSelected(index, selected=true)` 设置当前筛选范围内的一行；`selectPage(selected=true)`、`selectAll(selected=true)` 设置当前页或全部筛选结果；`clear()` 清空选择。

index 只对当前缓存有效，刷新成功后选择会清空。右键菜单尚未接入，本次仅提供选择状态与数据读取接口。

## 验证记录

缓存版本测试：`go test ./...`、`go vet ./...`；JavaScript 行为测试：`node --test tests/material-cache.test.cjs`。覆盖自动全量加载、默认条件、筛选与分页不查询数据库、按账号恢复缓存、范围合并、来源 WHERE，以及使用缓存导出。实库对照原 SQL：全量 46958 条，默认条件 10318 条，均保留 26 个显示字段。

2026-12-25：真实 SPD 账号登录、数据库分页、11 项组合筛选已通过。全量查询及 XLSX 导出均为 46958 条记录、26 个字段；导出文件约 6.17 MB，工作表 XML 已逐行解析验证，确认包含全部 46958 条数据。`go test ./...`、`go vet ./...` 与可执行文件构建通过。自动化测试覆盖参数化筛选、停用状态取反、分页、NULL 值、导出上限、鉴权限制，以及长编码和公式样式文本的导出处理。
