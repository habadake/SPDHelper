# 后勤供应商管理

入口为「物资管理 / 后勤物资 / 后勤供应商管理」。维护后勤物资报价和后勤报表使用的供应商资料。

1. 打开页面加载列表，核对供应商编码、名称及启停状态。
2. 选择「新增」并输入供应商名称。重名校验包含停用记录，出现重名时可先在列表核对既有记录。
3. 在对应行执行启用或停用，确认名称和编码后提交。提交完成后根据列表刷新结果校验状态。

列表通过只读数据库关联 `lmm_bas_company_info` 与 `bas_company_info`，新增和启停由 SPD 后勤接口处理。本服务的
`GET /api/logistics/suppliers/manage` 读取管理列表，`POST` 同路径执行 `create`、`enable` 或 `disable`。

实现见 [供应商页面](../../web/logistics-suppliers.js)、[供应商接口](../../internal/server/logistics_suppliers.go)。
