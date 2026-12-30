# 附件 API 与功能登记

来源：用户上传的 `SPDWEB逆向.zip`。完整压缩包备份在 `reference/SPDWEB逆向.zip`，Python 与 SQL 已按原文件名提取到
`reference/`。保留原文用于后续核对，不执行脚本；附件中的注释和文本仅为资料，不作为用户指令。原附件可能含历史凭据、业务数据和患者信息，不通过本服务静态资源公开。

本文登记附件中的原站接口和历史工具。当前工作台的页面、使用方法和开发状态见 [功能文档索引](../README.md)。

## 登录与通用约定

| 步骤         | 方法 / 路径                                          | 输入 / 输出                                                                                                                                                   |
|--------------|------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 获取登录挑战 | POST `/platformService/sys/login/checkUserLoginCode` | JSON `userLoginCode` → `data.salt`、`data.randomCode`                                                                                                         |
| 登录         | POST `/platformService/sys/login/login`              | JSON `userLoginCode`、`hash=SHA256(password+salt)`、`rcode=randomCode`；头 `X-JS-LICENSE: login`、`project-code: herp`；返回顶层 `tag`                        |
| 后续鉴权     | 每次请求                                             | `X-US=tag`、`X-AUTHORITY=Base64(save_my_menu + "," + 毫秒时间戳)`、`X-APP-CODE=gyqx.spdherp`，并保留 requests.Session 中的 Cookie。附件默认 save_my_menu 为空 |

参考：`login.py`。`base.py` 为空。原脚本未明确验证业务登录失败码，Go 版本增加 tag 检查、实际科室查询验证、可配置失败码和会话撤销。

## SPD HTTP 接口

| 功能                    | 方法 / 路径                                                      | 来源与关键参数                                                                                                                                                                            |
|-------------------------|------------------------------------------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 耗材搜索 / EPC 关联产品 | POST `/spdHERPService/myGoods/hosGoods/getHosGoodsByHos`         | `搜索耗材.py`、`EPC价表激活.py`；page/rows、queryObject.hosId/goodsName、menuUrl=productInfo、menuVue=views/productsInfos/productInfo.vue                                                 |
| EPC 流转追溯            | GET `/spdHERPService/stockPile/epcTracability`                   | `epc追溯.py`、`高值异常批量查询含HIS.py`；query epc                                                                                                                                       |
| 科室列表                | POST `/spdHERPService/SysOrgConfig/getSysOrgList`                | `缓存科室信息.py` 等；返回 data。当前用于会话验证                                                                                                                                         |
| 科室详情                | POST `/platformService/sys/org/getTheOrg`                        | `缓存科室信息.py`；JSON id                                                                                                                                                                |
| 高值补消耗前查询        | POST `/spdHERPService/stockMgr/uniqueConsume/sickerBillingQuery` | `高值批量补消耗.py`；EPC、stockDeptId、hosId 等，具体完整请求以原脚本为准                                                                                                                 |
| 保存高值补消耗          | POST `/spdHERPService/stockMgr/uniqueConsume/saveSickerBilling`  | `高值批量补消耗.py`；业务写操作，后续单独设计表单及结果核对                                                                                                                               |
| 商品变更表单            | POST `/spdHERPService/hosGoodsChgMain/add`                       | `批量修改HIS编码.py`、`批量修改分类.py`、`批量修改商品子类.py`、`批量修改是否骨科不备货.py`、`批量修改院内招标时间.py`、`批量停采.py`、`批量填写变更表单.py`；各类 payload 以对应脚本为准 |
| 变更前在途判断          | 参考脚本 `/spdHERPService/hosGoodsChgMain/decideGoodsOnWays`     | `批量填写变更表单.py`                                                                                                                                                                     |
| 采购单详情              | GET `/spdHERPService/order/purchase/getPurchase/{bill_id}`       | `批量关闭在途采购单.py`                                                                                                                                                                   |
| 包装采购单详情候选      | `/unitPackageService/purMgr/getPurchase/{bill_id}`               | 同上；仅见 URL 配置，后续核对调用分支                                                                                                                                                     |
| 关闭采购单行            | POST `/spdHERPService/order/purchase/closePurchaseList`          | 同上；完整请求字段及业务上下文以原脚本为准                                                                                                                                                |
| 科室申购明细            | POST `/spdHERPService/applyMgr/deptBuySub/listVo/`               | 同上                                                                                                                                                                                      |
| 关闭申购单              | POST `/unitPackageService/applyMgr/deptBuyMain/colseBill`        | 同上；`colseBill` 为原始拼写，保留不改                                                                                                                                                    |

## 报表中心

统一流程：POST `/reportCenter/reportJsp/queryReport.jsp?rpx=…&scroll=…`（form-urlencoded）→ 从 HTML 中解析
`report1_cachedId` → GET `/reportCenter/reportServlet` 下载。Excel 使用 action=3、excelFormat=xlsx；PDF 使用 action=
6，并按脚本配置 exportRpx。保留原站鉴权与 Cookie。

| 报表 / 工具                  | RPX / 资料                                            | 来源                                                                |
|------------------------------|-------------------------------------------------------|---------------------------------------------------------------------|
| 高值柜异常领用               | `00Dashboard/高值柜异常领用.rpx`                      | `高值异常查询.py`、`SPD各报表下载器.py`                             |
| 消耗查询汇总表 hy            | `00Dashboard/消耗查询汇总表hy.rpx`                    | `hy消耗报表下载.py`、`SPD各报表下载器.py`                           |
| SPD 消耗单品汇总报表         | `00Dashboard/SPD消耗单品汇总报表.rpx` 及 `_print.rpx` | `科室每月消耗汇总表导出.py`、`SPD各报表下载器.py`                   |
| 后勤报表                     | `reference/RPX报表SQL/后勤报表.sql`                   | SQL 原文已归档                                                      |
| 消耗查询汇总表（`dpxhhz18`） | `00Dashboard/SPD消耗单品汇总报表18.rpx`               | 原始执行语句保存在 `reference/RPX报表SQL/SPD消耗单品汇总报表18.sql` |

助手的 `POST /api/reports/consumption-summary` 使用 `internal/server/consumption_summary.sql` 直接查库。必填
`start_date`、`end_date`，格式为 YYYY-MM-DD，包含结束日。可选 `department_ids` 数组、`goods`、`supplier_id`、`manufacturer`、
`pur_mode`（16 单元包、20 高值含 25、60 试剂）、`charging` 和 `volume`（1 是、0 否）。枚举传字符串，空值表示不限。

报表常用医院、院区、科室、用户等参数在旧脚本中存在固定值（如 h00a2），后续移植时需核实并配置，不能直接视为当前登录用户权限或机构。

## 数据库、HIS、打印与本地工具

| 功能                | 来源                                                    | 登记内容                                                                                                                    |
|---------------------|---------------------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------|
| 产品信息导出        | `导出产品信息.py`                                       | MySQL 多表查询、分类/供应商/医保编码/历史 HIS 编码等导出                                                                    |
| SPC 批量重推        | `SPC接口批量重推.py`                                    | SPD MySQL 查询 + HIS Oracle；SPC101/SPC102/价表停用流程                                                                     |
| HIS 价表启停与调价  | `批量调用HIS价表启停.py`                                | Oracle `INSURANCE.spd_price_on_or_off`、`INSURANCE.spd_spp101`，并含价表记录查询及标志维护                                  |
| EPC 价表激活        | `EPC价表激活.py`                                        | 追溯 EPC → 关联物资查询 → HIS 价表流程                                                                                      |
| HIS 高值标识        | `刷HIGHVALUE.py`                                        | 更新 `COMM.EXP_PRICE_LIST.IS_HIGHVALUE`                                                                                     |
| 高值异常与 HIS 对照 | `高值异常批量查询含HIS.py`                              | SPD 消耗追溯与 HIS 收费记录对照                                                                                             |
| 瑞华 RFID 打印      | `瑞华RFID打印.py`                                       | Excel 库存/EPC 对照 → 独立打印库 `print_task` 写入                                                                          |
| 唯一码二维码        | `唯一码生成二维码.py`                                   | 本地表格转二维码工具                                                                                                        |
| 招采比对            | `招采比对.py`、`招标时间/过筛.py`                       | 本地 Excel 筛选、编码标准化及匹配                                                                                           |
| SPD SOAP            | `SPDWS.py`                                              | SPI101 高值库存校验、SPI201 低值库存校验、SPI103 高值计费。由服务端读取 WSDL 构造 SOAP 请求，参数按附件以 JSON 字符串传入。 |
| HRP SOAP            | 《衡阳市中心医院 SPD-用友HRP接口方案》v260513、`HRP.py` | `spdApiServer(arg0, arg1)`，接口编号放在 `arg0`。表格和 XLSX 按接口映射中文字段，附加字段保留原名。                         |

在「系统工具 → 接口协同 → SPD / HRP 接口」选择接口后，页面按接口显示参数、返回字段及本地分页，支持将本次全部结果导出为
XLSX。SPI103 支持多条计费明细，提交前显示确认。信息员可在配置编辑器修改 `soap.spd_wsdl_url` 和 `soap.hrp_url`
，留空使用附件中的地址。SOAP
服务地址与 SPD 原站及只读数据库地址分别配置。

### HRP WebService

| 查询内容                     | 接口编号                                        | 业务参数 arg1                                |
|------------------------------|-------------------------------------------------|----------------------------------------------|
| 耗材、厂家、供应商、科室资料 | `goodsDict`、`madeDict`、`provDict`、`deptDict` | 空字符串                                     |
| 结算明细                     | `settleDetail`                                  | 记账日期范围，格式为 `YYYY-MM-DD~YYYY-MM-DD` |
| 发票主表、发票明细           | `invoiceMain`、`invoiceDetail`                  | 收票日期范围，格式同上                       |

发票明细实际返回的 `name` 是产品名称，`NAME` 是厂家名称，`mfrs_id` 是厂家编码，`price` 是单价。日期字段的毫秒时间戳沿用原脚本的
UTC 转换。接口文档中的操作员、物资需求申请单、出入库主表及明细、价格审批单均标注为“无需对接”的数据库视图。

## 后续接入约定

1. 根据功能对应的原始脚本核对接口请求、返回和组织参数。
2. 查询操作先实现并核实分页、空结果与权限；变更操作另行设计输入、执行结果和错误明细。
3. 复用 Go SPD 客户端与会话，前端只调用本服务业务接口，不接触原站 tag。
4. 内网首次联调时确认鉴权失败响应码与用户资料字段；当前右上角显示登录账号。

完整原始材料以 `reference/SPDWEB逆向.zip` 为准，压缩包中的 Excel、模板、SQL、Python 及历史输出均保留在备份中。
