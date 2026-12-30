# 版本与在线更新

界面左下显示当前版本和发布日期。版本来源为 [源码版本](../../internal/version/version.go) 的 `Current`。Release 标签格式为
`v主版本.次版本.小版本`。

1. 信息员从工作台顶部检查更新，部署配置使用 `github_repository_url` 指向公开仓库。
2. 附件可用时由编译版下载并校验对应平台文件。确认安装后服务替换程序，并沿用启动参数和工作目录。
3. 新进程启动失败时尝试恢复旧程序。可在程序目录的 `.spdhelper-update-*` 内找到 `update.log` 检查执行结果。
4.
信息员可在定时任务中启用软件自动更新并设置每日执行时间。检查发现可安装的新版本时，沿用同一个下载校验和重启流程。 [定时任务](scheduled-tasks.md)

服务接口包括 `GET /api/version`、`GET /api/update/check`、`POST /api/update/install`
。发布流程见 [项目 README](../../README.md#版本与发布)
，实现见 [更新接口](../../internal/server/update.go)、[更新执行](../../internal/update/worker.go)。
