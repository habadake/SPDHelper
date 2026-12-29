# SPD Helper 开发约定

- 版本的唯一来源是 `internal/version/version.go` 中的 `Current`，界面显示为 V主版本.次版本.小版本。
- GitHub Release 标签必须与源码版本一致，使用 v主版本.次版本.小版本。
- 科室选择统一复用 `web/pickers.js` 中的 `createDepartmentPicker`，按业务场景使用可搜索的单选或多选。
