# 角色权限分配

入口为「系统工具 / 权限管理 / 角色权限分配」。用于维护角色及其可访问的菜单和页面功能。

1. 打开角色列表，按任务选择新增、编辑、复制或删除。维护前核对角色名称及所属机构。
2. 选择角色后检查菜单树，可以按菜单名称搜索。先确认菜单层级与所选角色，再提交菜单权限。
3. 选择有功能项的菜单，单独核对该角色可用的功能权限并保存。返回后重新加载所选角色，按实际结果核对。
4. 如要将角色关联到具体人员，使用 [用户角色管理](user-roles.md)。

`GET /api/role-permissions` 与 `GET /api/role-permissions/elements` 读取角色、菜单或功能项。写入通过
`POST /api/role-permissions/{action}`，由后端核对原站对应菜单权限、机构和角色后调用 SPD。

实现见 [权限页面](../../web/permissions.js)、[角色权限接口](../../internal/server/role_permissions.go)。
