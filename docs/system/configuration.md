# 配置管理

入口为顶部「配置」按钮，面向在部署机器通过回环地址登录的信息员。部署配置结构见 [配置示例](../../config.example.json)。

1. 打开配置窗，可使用表单或原始 JSON。
2. 核对 SPD 地址、MySQL 只读连接、服务器监听、数据目录及适用的通知、供应商和 SOAP 配置，然后保存。
3. 保存时后台校验新配置及编辑版本。遇到版本冲突时重新读取最新文件再修改。应用结果与是否需要进一步操作以保存反馈为准。
4. 直接编辑磁盘文件时，重启应用载入。迁移数据目录应保留已有密钥和数据库文件。

配置读取使用 `GET /api/settings/config`，保存使用 `PUT /api/settings/config` 并通过 `If-Match`
核验修改版本。实现见 [编辑器接口](../../internal/server/config_editor.go)、[配置重载](../../internal/server/config_reload.go)。
