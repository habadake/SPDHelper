# SPD Helper 功能文档

按工作台顶部菜单浏览。每个页面有独立文档，包含使用入口、操作步骤、业务口径和相关实现。待开发入口标明当前状态与可用入口。

## 工作台

- [工作台概览](workbench/overview.md)
- [SPD内网](workbench/spd-intranet.md)
- [SPD供应商](workbench/spd-supplier.md)

## 物资管理

- [耗材维护](materials/material-maintenance.md)
- [产品变更单管理](materials/change-bills.md)
- [产品变更明细](materials/change-details.md)
- [三级库库存查询](materials/level-stock.md)
- [三级库平账](materials/level-adjustment.md)
- [后勤物资目录](materials/logistics-catalog.md)
- [后勤供应商管理](materials/logistics-suppliers.md)

耗材维护专题包括 [批量变更](materials/material-change.md) 和 [科室导入与货位维护](materials/department-import.md)。

## 采购管理

- [采购单管理](procurement/purchase-orders.md)
- [批量停采](procurement/bulk-stop.md)（独立菜单待开发，可从耗材维护操作）
- [关闭在途采购单](procurement/close-in-transit.md)（独立菜单待开发，可从变更单操作）

## 高值管理

- [EPC 追溯](high-value/epc-trace.md)
- [高值异常查询](high-value/cabinet-exceptions.md)
- [批量补消耗](high-value/bulk-consumption.md)
- [EPC 价表激活](high-value/epc-price-activation.md)（待开发）

手机应用接入见 [手机扫码接口](high-value/epc-mobile-api.md)。

## 报表中心

- [消耗查询汇总表](reports/consumption-summary.md)
- [消耗查询明细表](reports/consumption-detail.md)
- [入库明细表](reports/stock-in.md)
- [出库明细表](reports/stock-out.md)
- [后勤报表](reports/logistics.md)
- [物资入库分类汇总三](reports/stock-classification.md)

## 系统工具

- [科室管理](system/departments.md)
- [科室人员管理](system/department-staff.md)
- [定时任务](system/scheduled-tasks.md)
- [RFID 与二维码](system/rfid-qr.md)（待开发）
- [用户角色管理](system/user-roles.md)
- [角色权限分配](system/role-permissions.md)
- [SPC 接口重推](system/spc-retry.md)（待开发）
- [HIS 价表维护](system/his-price-list.md)（待开发）
- [SPD / HRP 接口](system/spd-hrp-soap.md)

应用管理见 [配置管理](system/configuration.md) 和 [版本与在线更新](system/update.md)。

## 参考资料

- [附件接口目录](references/api-catalog.md)
- [附件文件清单](references/attachment-files.md)
- [项目启动与发布](../README.md)
