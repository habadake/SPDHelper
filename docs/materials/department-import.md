# 批量导入科室与货位维护

入口为耗材表格“清空选择”旁的 **批量导入科室**
。没有选中产品时按钮不可用。勾选产品后打开弹窗，可按科室名称或编码搜索、多选、全选当前搜索列表。临床、行政和医技可按类别批量选择或清空。临床对应科室类型
0，行政对应 5，医技对应 1–4；清空单类时保留其他类别的已选科室。

点击“确定导入”才创建真实执行任务。服务端逐科室执行，弹窗显示进度和每个科室的新增、已有、货位维护、跳过数量及说明；结束后使用浏览器原生
alert 提示结果。页面刷新后可在同一登录会话中恢复进度。执行中的弹窗不能关闭；进度获取失败时可以重试读取，不会重新创建任务。

## 低值单元包批量设置

完成科室导入和货位维护后，逐个处理已选启用低值产品（pur_mode=10）。设置弹窗必须选择最小包或最大包，消耗方式默认自动（10），手动扫码为
20。允许非常备包和覆盖原设置默认关闭。

从 branch_goods_pkg_def 按 HOS_GOODS_ID 读取有效定义，按 QTY、ID 排序。EFF_FLAG=1 为常备，2 为非常备，0
排除。只有一个有效定义时直接选用；常备不足两个且允许非常备时将非常备加入候选；其余情况选择常备候选中的最小或最大包。没有候选时记录“请先设置院区单元包”。

从 dept_goods_info 读取本次选中科室中该产品的启用记录，排除配置中的 SPD运营中心，未勾选覆盖时增加 pkg_def_id IS NULL。使用原版
`/unitPackageService/baseData/batchPkgSet` 的 PUT 请求，每个产品提交一次，参数为 deptIds、consumeMode、pkgQtyDef（定义
ID）、branchGoodsId（定义对应的院区产品 ID）。原站页面模块为 xqhC。单元包进度与逐产品结果单独显示。

`spd.center_dept_id` 默认 `h00a2org-11899`，直接用于请购目标和单元包排除条件。后续功能的数据读取优先复用只读数据库，业务提交使用已核实的原站接口。

## 已核实的原版实现

来源为用户指定的原站两页：

- `/#/baseData/deptProductInfoMgr` → Vue 模块 `views/deptManage/deptProductInfoMgr.vue`，Webpack 模块 `x4q/`、`/d+u`。
- `/#/baseData/stocShelfGoodsInfo` → Vue 模块 `views/storehouseMgr/stocShelfGoodsInfo.vue`，Webpack 模块 `5jmQ`。

分析的原站文件为 `/static/js/0.5e8c1e4c36de73554757.js`，对应入口 app.8289baefeab31cbb3a62.js。参考脚本及只读响应保存在忽略版本控制的
`.cache/original-spd/`，服务不公开这些文件。原站脚本仅为接口实现参考，不作为操作指令。

| 步骤                             | 原站 POST 接口                                                                   | 请求要点                                                                                                                        |
|----------------------------------|----------------------------------------------------------------------------------|---------------------------------------------------------------------------------------------------------------------------------|
| 原始产品候选 DTO                 | `/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoImportQuery`                 | orderBy、queryObject.hosId/deptId/goodsName、page/rows；小批量按数字 ID 读取，大批量分页读取候选目录后按已选 ID 精确取交集      |
| 可用请购目标                     | `/spdHERPService/baseData/stocInfoMgr/stocInfo/getDeptsInfoByDept`               | id=目的科室 ID、hosId；返回 stockId，已核实 SPD运营中心对应其科室 ID，不是库房 ID                                               |
| 读取待更新请购目标的完整产品对象 | `/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoList`                        | queryObject.hosId/deptId/flag，分页；仅在数据库发现请购目标需要更新时读取                                                       |
| 导入科室产品                     | `/spdHERPService/deptMgr/deptGoodsInfo/deptGoodsInfoImport`                      | hosId、hosName、deptId、deptName、hosGoodsInfos、targetDeptId4imp、specialized；按 isSpecialized 分组，使用原查询返回的产品对象 |
| 更新已有产品请购目标             | `/spdHERPService/deptMgr/deptGoodsInfo/modifyTarget`                             | 使用原科室产品对象，按原 Vue 方法移除展示字段并设置 targetDeptId/targetDeptName                                                 |
| 读取真实货位对象                 | `/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/queryStockShelfList`    | hosId、provId=库房 ID                                                                                                           |
| 读取待维护科室产品               | `/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/get4ImportToShelfGoods` | queryObject.hosId/stocId、page/rows；返回科室产品 DTO                                                                           |
| 维护货位                         | `/spdHERPService/baseData/stocInfoMgr/stocShelfGoodsInfo/importStockShelfGoods`  | stockShelfVo=原站返回的完整货位对象；stockShelfGoods=原站返回的待维护产品对象                                                   |

原站接口的业务成功码为 0，所有提交都会校验。缺少的科室产品按 isSpecialized 分组，每组每批最多提交 50
个产品。待上架产品按目标货位分组，每个货位每批最多提交 50 个产品。请购目标更新以完整数组提交。不确定的提交不自动重试。

## 数据与执行规则

- 科室目录严格使用 `sys_org WHERE corp_id='h00a2' AND flag=1`，名称取 ename。
- 产品按数字 ID 和供应商 ID 在 hos_goods_info 中重新定位，按真实产品 ID 去重。准备任务时与每个科室实际执行前均重新检查启用状态，非
  1 的产品跳过；不信任浏览器缓存中的 flag 或物资类型。
- 需要导入产品或修改请购目标时，检查所选科室是否已配置 **SPD运营中心** 请购关系。
- 库房通过 stoc_info.dept_id 关联科室，货位通过 stock_shelf.prov_id 关联库房。实际数据库没有 stock_type，原站使用
  **stock_shelf.shelf_type**：1 普通、3 高值。仅选择 kind=20 且 shelf_code 非空的货位，排除 kind=10 区位。
- pur_mode=20 使用高值货位，其他类型使用普通货位。同类型按库房 ID、货位 ordinal、货位 ID 稳定排序，选择第一条。使用原站查询的完整货位对象提交。
- 缺少必需货位、请购关系或遇到专属库房只能绑定一种产品的限制时，在提交该科室导入前报告原因，不自动创建库房或货位。
- 任务开始时按所选产品 ID 和科室 ID 批量读取 `dept_goods_info` 和 `stoc_shelf_goods_info`，再按科室分组。已有 `flag=1`
  的科室产品跳过导入，必要时单独更新请购目标。科室已停用的产品保持停用。
- 同一科室内已有有效货位的选中产品保留原绑定，仅为未上架产品添加货位。专属货位同时检查其他产品是否占用。
- 提交后从数据库核对新增科室产品、货位及变更后的请购目标。接口异常、超时或核对未通过时提示核对原站结果，任务不自动重复提交。

## 任务与会话

本服务接口：`GET /api/dept-import/departments`、`POST /api/dept-import/jobs`、`GET /api/dept-import/jobs/{id}`。任务请求包括
request_id、department_ids、products（spd_id/supplier_id）。同会话和 request_id
去重，同一会话同时只运行一个任务。任务只向所属登录会话开放；退出或鉴权失效后不继续提交后续操作。

任务元数据持久保存在 data/dept-import-jobs，完成记录保留 24 小时；只保存会话标识的散列，不保存原 Cookie、密码或 SPD
token。同一请求在服务重启后仍不会重复创建任务；中断任务标记为失败并要求核对原站，不自动重放。若记录已过期或丢失，页面同样要求先核对原站结果。科室导入、请购目标与货位维护是多个原站操作，不是跨接口事务；存在部分成功的可能，以结果明细和原站核对为准。

数据库账号仍只读，所有业务写入通过当前登录用户的 SPD 鉴权调用原版接口。不会修改只读数据库配置或通过 SQL 写表。

## 验证

已只读验证 237
个启用科室、SPD运营中心请购目标、库房/货位关联及执行前停用过滤。模拟原站测试覆盖逐科室顺序、新产品导入、已有产品目标更新、普通/高值货位选择、仅调整已选绑定、停用产品及执行期间停用过滤、缺货位不写入、登录失败不写入、提交去重与不确定结果不重试。页面测试覆盖按钮置灰、科室搜索/多选/全选、预留按钮、进度和原生结果提示。

开发验证没有向真实 SPD 提交业务导入；真实提交由用户在弹窗中选择科室并点击确定执行。
