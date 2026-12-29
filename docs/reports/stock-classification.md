# 物资入库分类汇总三

入口为「报表中心 / 专项报表 / 物资入库分类汇总三」。按单个结算月份、供应商汇总物资分类金额。

1. 选择一个结算月份。页面按北京时间计算默认值，每月 1 至 10 日默认上上月，11 日零点起默认上月。
2. 可选供应商，提交查询后按供应商升序查看分类金额与底部合计。
3. 表格字段依原版顺序固定，在本地分页。导出包含完整结果和合计。

服务基于只读数据库按 `settle_month` 取数。金额在供应商行上保留两位小数，底部合计对已显示的两位小数金额相加。

`POST /api/reports/stock-classification` 接收 `month`（YYYY-MM）及可选 `supplier_id`，返回 `columns`、`rows`、`total`。供应商列表由
`GET /api/reports/stock-classification/suppliers` 提供。

实现见 [报表页面](../../web/stock-classification.js)、[统计服务](../../internal/server/stock_classification.go)、[结算 SQL](../../internal/server/stock_classification.sql)。
