# 消耗查询明细表

入口为「报表中心 / 消耗报表 / 消耗查询明细表」。以业务明细核对消耗物资、消耗时间、单据和患者相关资料。

1. 输入消耗日期范围，或使用上个完整财务月快捷项。
2. 分别选择库存科室和计费科室，再按产品、单据号、采购模式、供应商、厂家、是否收费和是否带量缩小范围。
3. 查询后分页核对明细。患者资料可能缺失，病案号按来源字段展示。退库的计费科室会按补充关联回溯，单据号按采购模式取对应来源。
4. 导出使用已执行查询的结果范围，按当前可见字段生成 XLSX，分批读取并展示进度。数量、价格等按数值写入，编码或 ID 以文本保留。

`POST /api/reports/consumption-detail` 首次接收筛选，后续分页使用返回的 `query_id`。单页最多 500 行，索引与登录会话关联，过期后重新查询。导出通过
`POST /api/reports/consumption-detail/export`，进度由 `GET /api/reports/export-progress/{id}` 提供。

实现见 [前端页面](../../web/consumption-summary.js)、[明细查询](../../internal/server/consumption_detail.go)、[明细 SQL](../../internal/server/consumption_detail.sql)、[分批导出](../../internal/server/consumption_detail_export.go)。
