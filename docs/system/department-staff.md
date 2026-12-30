# 科室人员管理

入口为「系统工具 / 基础工具 / 科室人员管理」。用于按科室维护人员资料和重置密码。
“所属科室”是人员所在科室。“管理科室”按本院人员绑定的库房汇总，显示库房对应的启用科室，同名去重后用“、”分隔。未绑定时留空。

1. 从科室下拉选取科室，或输入姓名、账号进行列表筛选。
2. 从行操作打开编辑表单，按返回的科室与字段选项修改资料后保存。可以新增时，选择一个科室后进入新增可自动带入该科室。当前新增入口仅向满足器械科条件的账号开放。
3. 密码重置时核对账号、姓名与所属科室，确认后提交并查看反馈。

列表由 `GET /api/department-staff` 提供，表单和地址分别走 `GET /api/department-staff/form` 和
`GET /api/department-staff/addresses`。资料保存用 `POST /api/department-staff`，密码重置用
`POST /api/department-staff/reset-password`。后台根据原站菜单和组织范围确定可操作的目标。

实现见 [人员页面](../../web/departments.js)、[列表与密码重置](../../internal/server/department_staff.go)、[人员编辑](../../internal/server/department_staff_edit.go)。
