# 三级库库存查询

入口为「物资管理 / 三级库管理 / 三级库库存查询」。用于了解选定科室内某物资的库存总量。

1. 从科室选择器选取科室，按需填入物资 ID 后查询。
2. 查看科室及 ERP 编码、物资 ID、HIS 编码、名称、规格、生产厂家、供应商、计费属性和库存数量。
3. 总量按科室与物资 ID 汇总，零库存隐藏。需要定位具体效期、批号或包装记录时进入 [三级库平账](level-adjustment.md)。

服务端以科室所属机构作为查询范围，从已配置的 MySQL 只读库取数。汇总结果不区分单个库存包装。页面调用 `GET /api/level-stock`。

实现见 [库存查询页面](../../web/level-stock.js)、[服务处理](../../internal/server/level_stock.go)、[库存汇总 SQL](../../internal/server/level_stock.sql)。
