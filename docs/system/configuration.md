# 配置管理

## Windows 首次启动

在 Windows 桌面启动 SPD Helper 时，如果配置文件缺失或需要补全，默认浏览器会打开本机配置页。填写 SPD 原站和 MySQL
只读账号后，选择「保存并打开工作台」。浏览器会跳转到工作台，临时配置页随即关闭。

已有有效配置时，程序启动后进入任务栏通知区域。单击托盘图标可打开工作台，右键可选择「退出」。如果通知区域折叠，请从隐藏图标中查找
SPD Helper。EXE 和托盘图标使用 [网页图标](../../web/favicon.png)，更新该图片后运行 `go generate .` 可重新生成 Windows
图标资源。

## 运行中的配置管理

入口为顶部「配置」按钮，面向在部署机器通过回环地址登录的信息员。部署配置结构见 [配置示例](../../config.example.json)。

1. 打开配置窗，可使用表单或原始 JSON。
2. 核对 SPD 地址、MySQL 只读连接、服务器监听、数据目录及适用的通知、供应商和 SOAP 配置，然后保存。
3. 保存时后台校验新配置及编辑版本。遇到版本冲突时重新读取最新文件再修改。应用结果与是否需要进一步操作以保存反馈为准。
4. 直接编辑磁盘文件时，重启应用载入。迁移数据目录应保留已有密钥和数据库文件。

## 开机自启动

在配置窗口顶部启用或取消「开机自启动」，设置即时保存，应用于后续开机。当前运行的服务会继续运行。注册项对应当前配置文件，记录编译版程序、配置文件的绝对路径及工作目录。迁移这些路径前取消旧注册，迁移后重新启用。

- Windows 使用开机触发的计划任务，以部署账号的 S4U 身份在后台运行。注册开机任务需要管理员权限。请将程序、配置和数据放在该账号可访问的本地目录。
- Linux 使用 systemd 250 或更新版本的用户服务。注册时启用该用户的 linger，使用户服务可以在登录前启动。取消自启动时保留该账号的
  linger 设置。若系统要求授权，由系统管理员先执行 `loginctl enable-linger <部署账号>`，然后使用部署账号启用自启动。

也可以使用命令行查询、启用或关闭。从部署工作目录执行 `spdhelper -config /path/to/config.json -autostart status`，将
`status` 换成 `enable` 或 `disable` 即可操作。Windows 下使用实际的 `.exe` 路径和配置路径，并在需要时使用同一部署账号打开管理员终端。

启动设置使用 `GET /api/settings/autostart` 查询，`PUT /api/settings/autostart` 提交 `enabled`。

## 配置文件接口

配置读取使用 `GET /api/settings/config`，保存使用 `PUT /api/settings/config` 并通过 `If-Match`
核验修改版本。实现见 [编辑器接口](../../internal/server/config_editor.go)、[配置重载](../../internal/server/config_reload.go)。
