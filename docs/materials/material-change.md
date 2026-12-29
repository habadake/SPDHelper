# 耗材批量变更与原版关键信息规则

原版路由 `#/baseData/productKeyInfoMgr` 对应 `views/productsInfos/productKeyInfoMgr.vue`。本次从本地缓存
`.cache/original-spd/0.5e8c1e4c36de73554757.js` 提取模块 `MRrm`（页面逻辑）和 `8VxW`（业务类型及状态字典），并与 `reference/`
内的 Python 脚本交叉核对。

## 使用入口

在「物资管理 / 医疗耗材 /
耗材维护」勾选目标物资。右键点击任一已选行，选择变更动作，按提示填写参数与备注。先预览实际目标数，再确认提交并核对每批变更单号。需要审批时使用 [产品变更单管理](change-bills.md)。

工作台使用 `POST /api/materials/change/preview` 和 `POST /api/materials/change/submit`。以下是页面和服务端使用的原站业务规则。

## 耗材维护右键菜单对应类型

下表的类型和值来自原版 `confirmSelect` 方法。数据库字段用于确定当前状态及过滤重复操作。

| 菜单操作      | maintainStatus | oldValue       | newValue    | 当前值来源                             |
|---------------|---------------:|----------------|-------------|----------------------------------------|
| 启用          |             10 | 11             | 10          | `hos_goods_info.flag`                  |
| 停用          |             11 | 10             | 11          | `flag`                                 |
| 启用采购      |             30 | 31             | 30          | `can_purchase`                         |
| 停用采购      |             31 | 30             | 31          | `can_purchase`                         |
| 可收费        |             40 | 41             | 40          | `charging`                             |
| 不可收费      |             41 | 40             | 41          | `charging`                             |
| 临采          |             20 | 21             | 20          | `temp_purchase`                        |
| 常采          |             21 | 20             | 21          | `temp_purchase`                        |
| 变更 HIS 编码 |             60 | 原 HIS 编码    | 新 HIS 编码 | `erp_code`（原版 `erpCode`）           |
| 变更招标时间  |            110 | 原招标时间     | 新招标时间  | `ext_datetime2`（原版 `extDatetime2`） |
| 可不备货      |            115 | 原骨科不备货值 | `"1"`       | `ext_int8`（原版 `extInt8`）           |
| 备货入库      |            115 | 原骨科不备货值 | `"0"`       | `ext_int8`                             |

启停、采购、计费、临采、骨科不备货均属于二值操作，应按实际当前值去除已符合目标状态的材料。同一个完整 `hosGoodsId` 仅出现一次。HIS
与招标时间保留所选材料，由相应业务校验处理输入。

招标时间的原版控件采用 `yyyy-MM-dd HH:mm:ss` 格式。Python 参考脚本的招标时间旧值、新值写成了
30、31，实际原版明确使用日期值，应以原版为准。骨科不备货原版的选项为字符串 `"0"`（否）和 `"1"`（是）。

## 变更单状态

| status | 原版含义 |
|-------:|----------|
|     10 | 保存     |
|     20 | 提交     |
|     30 | 生效     |
|     40 | 驳回     |

界面中的直接提交勾选对应 `status=20`，未勾选对应 `status=10`。启停根据耗材维护功能要求固定使用 `10`，通过原版后续审核流程生效。

## 新建单据请求

`POST /spdHERPService/hosGoodsChgMain/add`

原版初始化及 `editSubmit` / `save` 使用以下结构（以启用计费并保存为例）。其中 `fillName` 来自登录用户的 `ename`，`subList`
每个明细填写用户输入的备注。

```json
{
  "id": "",
  "hosId": "",
  "maintainStatus": 40,
  "validationDate": null,
  "expiredDate": null,
  "status": 10,
  "review": "",
  "subList": [],
  "fillName": "当前登录用户姓名",
  "attchementList": [],
  "addAttchementList": [],
  "removeAttchementList": [],
  "autoEffective": false,
  "planEffectiveTime": null,
  "directlyThrowException": true
}
```

明细由原版 `confirmSelect` 构建。以下是字段及商品对象的对应关系。

| 明细字段                                     | 来源                                                |
|----------------------------------------------|-----------------------------------------------------|
| `id`, `billId`                               | 空字符串                                            |
| `hosGoodsId`, `provGoodsId`                  | `id`, `provGoodsId`                                 |
| `oldValue`, `newValue`                       | 上表相应的旧值及新值                                |
| `oldMiGg`, `miGg`                            | `miGg`                                              |
| `oldMiType`, `miType`                        | `miType`                                            |
| `unit`                                       | `unit`                                              |
| `hosGoodsName`, `hosGoodsGg`                 | `goodsName`, `goodsGg`                              |
| `cname`, `certificateCode`, `mfrsName`       | `provName`, `certificateCode`, `mfrsName`           |
| `price`, `purMode`                           | `price`, `purMode`（原始编码，如 `10`、`20`、`60`） |
| `remark`                                     | 用户输入的备注                                      |
| `fieldCode3`, `definitionField16`            | 商品同名字段                                        |
| `regularDay`, `newRegularDay`, `regularType` | 本次类型默认 `""`, `""`, `0`                        |

原版商品选择接口为 `POST /spdHERPService/myGoods/hosGoods/getGoodsListByKeyInfo`，请求包含 `orderBy`、`page`、`rows`、
`queryObject`（医院 `hosId`、`maintainStatus` 及业务筛选项）。响应数组为 `data.data`（HTTP 响应体中的层级），总数为
`data.total`。从耗材数据库提取明细时应使用实际完整商品 ID，避免固定拼接医院前缀。

## 保存与提交前的业务校验

以下路径均位于 `/spdHERPService/hosGoodsChgMain/`，方法为 POST。

| 接口                             | 原版条件                                                             | 请求               |
|----------------------------------|----------------------------------------------------------------------|--------------------|
| `checkBeforeAdd`                 | `status=10` 时保存前检查在途单，据返回提示由用户确认是否继续         | 完整主单及明细     |
| `decideGoodsOnWays`              | 提交商品停用（11）、采购模式和原厂码变更（50、51、52、54）           | `subList`          |
| `decideGoodsOnWays4StopPurchase` | 提交停采（31）且 `sysConfigs.stopPurchaseValidOnWayBill` 为 `"true"` | `subList`          |
| `decideHisErpCode`               | HIS 变更（60）、非驳回且 `adjustCheckHisErpCode` 为 `"true"`         | `subList`          |
| `decideHisErpCodeBys`            | HIS 变更（60）、非驳回且 `isBysy` 为 `"true"`                        | `subList`          |
| `isUnitPkgDef`                   | 高值耗材变更（51）前检查单元含量                                     | 完整商品 ID 数组   |
| `decideGoodsOnWay`               | 包装数（91）非驳回操作，针对非低值耗材                               | 筛选后的 `subList` |

提交时原版逐行检查备注。HIS 在 `isBysy` 配置下还检查新旧编码是否相同及新值是否重复，并支持配置 `hisCodeSplitChar`
作为多编码分隔符。HIS 手动维护应展示商品 ID、名称、规格、原编码及可编辑的新编码。自动降序分配参考 Python 的 `L` + `yyMMdd` +
四位流水号，起始 9999，逐个递减，整个任务连续分配，并检查现有及待生效编码冲突。

原版在途检查若返回非空明细，会展示相应在途商品并提供过滤操作。保存时 `checkBeforeAdd` 的返回值为空则继续，存在提示则确认，错误则终止。业务响应
`code=0` 为成功，`code=-1` 的 `msg` 可能包含以 `br` 分隔的多条业务错误；应保留实际业务错误信息。

## 查看和关闭在途单

在产品变更单管理中，按物资 ID 数字部分、名称或规格查询时，助手在当前机构内按单据去重分页。明细和在途单表格仅显示、导出物资 ID
的数字后缀。关闭时仍以完整物资 ID、在途类型和单号核对 SPD 最新在途记录。

勾选后点击“关闭在途单”直接处理，完成后刷新在途列表。结果按实际关闭的明细或整单统计，同一低值采购单只处理一次。

| 在途类型     | 处理规则                                                                                                                                                                                                                                                                                                                     |
|--------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| 请购在途     | 用 `deptBuySub/listVo/` 读取明细，仅处理物资匹配、`ableClose=1` 且状态非空、不为 20、50、70、99 的行。按原版 `applyListBuy.vue` 向 `/unitPackageService/applyMgr/deptBuyMain/colseBill` 提交完整单行和关闭原因。返回码 0 或 99 后按单号、明细 ID 和物资 ID 回查，仅 `subState=99` 报成功。原版 `closeDeptBuySub/` 用于驳回。 |
| 高值采购在途 | 通过 `getPurchase` 读取原始明细，仅对物资匹配、未收满且未关闭的行调用 `closePurchaseList`。                                                                                                                                                                                                                                  |
| 低值采购在途 | 计划有效日期 `purchase.ext_datetime2` 为空或早于今天时，使用供应商平台会话整单关闭，包括同单其他物资。有效期当天仍有效，跳过处理。                                                                                                                                                                                           |
| 其他类型     | 跳过，保留原单。                                                                                                                                                                                                                                                                                                             |

## 单号获取与批量执行

原版的 `save` 成功回调仅检查 `code`、显示成功提示、刷新列表，未读取新增接口响应中的单号字段。列表使用
`POST /spdHERPService/hosGoodsChgMain/listByPage`，单据ID列绑定 `id`；详情使用
`GET /spdHERPService/hosGoodsChgMain/getById/{id}`。

列表请求结构为 `orderBy`、`queryObject`、`page`、`rows`，查询条件包括 `id`、`maintainStatus`、`fillName`、`status`、`sFillDate`、
`eFillDate`，列表数据位于响应体 `data.data`
。若新增响应未提供单号，可通过列表及详情核对完整明细、制单人、时间、变更类型、目标值和备注，再唯一确定单号。无法唯一匹配时应显示单号待核对，避免误报或重复建单。

耗材维护扩展应在过滤后显示实际目标耗材数量，每 100 个 ID
创建一张单据，并在每张单据处理结束后更新进度。提交过程中使用不可关闭的模态弹窗锁定页面；完成后显示已确认的单号、材料数量及失败原因。上述分批、右键菜单、弹窗交互为助手新增功能需求。

## 其他关键信息变更类型

产品变更单管理按原版 `PRODUCT_KEY_INFO_MGR_OPTIONS` 的顺序列出 45 项商品信息和 22 项拓展字段。筛选提交 `maintainStatus`
编码，列表与导出显示对应名称。当前医院使用默认字典。原版按配置追加的 65（27 位医保编码修改）、66（20
位医保编码修改）、67（特殊高值标记）仅用于识别历史单据。未知编码保留原值。

下表列出耗材维护右键菜单以外的变更类型。

| 类型编号                                      | 业务                                                                                 |
|-----------------------------------------------|--------------------------------------------------------------------------------------|
| 50 / 51 / 52 / 56                             | 低值 / 高值 / 试剂 / 捐赠物资                                                        |
| 53 / 54 / 55                                  | E 码 / 原厂码 / UDI 管理                                                             |
| 61 / 62 / 63 / 69                             | 医保编码 / 规格 / 型号 / 三项合并修改                                                |
| 64                                            | 原因备注                                                                             |
| 70 / 71                                       | 启用 / 停用计入成本                                                                  |
| 90 / 91 / 92                                  | JDE 编码 / 包装数 / 默认结算方式                                                     |
| 100 / 101                                     | 启用 / 停用 RFID 管理                                                                |
| 102 / 103 / 104 / 105                         | 阳采 ID / 编码 / 单价 / 是否线上采购                                                 |
| 106 / 107 / 108 / 109                         | HRP 编码 / 产品分类 / 医保单件名称 / 招标编码                                        |
| 111 / 112 / 113 / 114                         | 合规天数计算规则 / 计算值 / 是否植入性耗材 / 阳光平台组件编码                        |
| 116 / 117 / 118                               | 配套设备编码 / 名称 / 商品子类                                                       |
| 251 / 252 / 254 / 255 / 256 / 257 / 258       | 带量采购 / 重点监管 / 危险属性 / 采购类别 / 线上采购类别 / 18 类具体项 / 费用小类    |
| 259 / 260 / 261 / 262 / 263 / 264 / 265       | 限制请购 / 手工核销结算 / 收费分类 / 赠送分类 / 设备配套 / 准入方式 / 18 类管控耗材  |
| 266 / 267 / 268 / 269 / 270 / 271 / 272 / 273 | GCP / 专项资金 / 分类方式 / 病案归并 / 费用类别 / 医保分类 / 物资编码 / 集采项目名称 |

耗材维护页已接入以上右键操作，后端提供 `POST /api/materials/change/preview` 和 `POST /api/materials/change/submit`
。启停仅保存，其他操作默认勾选直接提交。确认前重新查询耗材当前值，提交时复核目标，每张单据最多 100 个商品 ID。备注上限 200
字符，HIS 变更单新旧值上限 36 字符，来自真实数据库字段长度。

已通过真实数据库和原站测试会话验证全部操作的只读预览、原版商品查询、医院业务配置以及 `FILLER`
制单人字段。正式新增接口的单号返回结构仍待实际业务提交验证。模拟新增接口验证了通过明细及制单人核对新单号的过程。
