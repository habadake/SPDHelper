# 科室管理

入口为「系统工具 / 基础工具 / 科室管理」。用于查看和维护当前会话业务范围内的科室基础资料。

1. 打开页面查看科室列表，核对名称、类型、地址、SPD 科室 ID 和 ERP 编码。
2. 点击「新增」填写科室名称、类型和相应地址、ERP 编码、备注。科室名称和类型为必填。
3. 从现有行进入编辑，SPD 科室 ID 只读。保存后刷新列表，核对显示值和业务选择器中的科室资料。

`GET /api/departments` 读取列表，`POST /api/departments` 接收新增或编辑数据。服务端按原站约定验证科室类型并调用 SPD
的组织相关接口。科室商品维护见 [科室导入](../materials/department-import.md)。

实现见 [科室表单](../../web/departments.js)、[科室接口](../../internal/server/departments.go)。
