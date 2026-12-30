# SPD / HRP 接口

入口为「系统工具 / 接口协同 / SPD / HRP 接口」。页面展示接口字段、按配置发起 SOAP 请求，并将响应显示为表格。

## 使用方法

1. 选择目标接口，根据页面参数说明填写业务数据或日期；空参数的基础资料查询可直接调用。
2. SPI103 接受多条计费明细，是实际计费操作，提交前需确认。
3. 查看请求结果、字段映射和分页。XLSX 导出本次全部结果，已知字段使用中文映射，额外字段保留原名。

| 接口组         | 接口                                                                      |
|----------------|---------------------------------------------------------------------------|
| SPD 库存校验   | SPI101 高值、SPI201 低值                                                  |
| SPD 计费       | SPI103 高值计费                                                           |
| HRP 基础资料   | `goodsDict` 耗材、`madeDict` 厂家、`provDict` 供应商、`deptDict` 科室     |
| HRP 结算和发票 | `settleDetail` 结算明细、`invoiceMain` 发票主表、`invoiceDetail` 发票明细 |

部署使用 `soap.spd_wsdl_url` 和 `soap.hrp_url` 指定服务。工作台通过 `GET /api/soap/interfaces` 获取目录，再用
`POST /api/soap/call` 请求指定接口。HRP 通过 `spdApiServer(arg0,arg1)` 调用，时间范围格式为 `YYYY-MM-DD~YYYY-MM-DD`
。具体字段见 [HRP 接口资料](../references/api-catalog.md#hrp-webservice)。

实现见 [接口工具页面](../../web/soap.js)、[接口目录与处理](../../internal/server/soap.go)、[SOAP 传输](../../internal/server/soap_transport.go)、[HRP 字段映射](../../internal/server/hrp.go)。
