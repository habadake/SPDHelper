# SPD Helper 开发约定

- 版本的唯一来源是 `internal/version/version.go` 中的 `Current`，界面显示为 V主版本.次版本.小版本。
- 版本号和发布日期由项目所有者手动维护。开发过程中不得自动递增或代设版本号，也不得自动修改发布日期。
- GitHub Release 标签必须与源码版本一致，使用 v主版本.次版本.小版本。
- 科室选择统一复用 `web/pickers.js` 中的 `createDepartmentPicker`，按业务场景使用可搜索的单选或多选。
- 日常开发、提交和推送统一在 `dev` 分支进行。
- 发布新版本时，由项目所有者先在 `dev` 设置源码版本，验证通过后将 `dev` 合并到 `main`。推送 `main` 后由 GitHub Actions
  构建并发布 Release。手动运行发布工作流时选择 `main`。
