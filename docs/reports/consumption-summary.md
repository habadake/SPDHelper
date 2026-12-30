# 消耗查询汇总表

入口为「报表中心 / 消耗报表 / 消耗查询汇总表」。口径对应原版 `dpxhhz18`（SPD 消耗单品汇总报表 18），按科室与物资等业务维度汇总结算数量和金额。

## 筛选与查看

1. 设置消耗开始、结束日期，包含结束日。「上个完整财务月」按每月 11 日至次月 10 日选取上一完整周期。
2. 可选科室、产品 ID／名称／规格、供应商、厂家、采购模式、是否收费和是否带量。采购模式包括单元包、高值和试剂。
3. 查询后查看科室、产品、单价、数量、金额、分类和编码。可调整表格字段，导出按当前可见列输出全部匹配结果。筛选区可收起或锁定。

## 统计口径

从只读库取得结算消耗，科室优先取关联手术室，缺失时使用来源科室。汇总时保留单价等分组维度，总金额为零的组排除。选择高值时覆盖采购模式
`20` 与 `25`。

`POST /api/reports/consumption-summary` 的必填字段为 `start_date`、`end_date`（YYYY-MM-DD）。可选 `department_ids`、`goods`、
`supplier_id`、`manufacturer`、`pur_mode`、`charging` 和 `volume`。

实现见 [报表页面](../../web/consumption-summary.js)、[汇总接口](../../internal/server/consumption_summary.go)、[汇总 SQL](../../internal/server/consumption_summary.sql)。
