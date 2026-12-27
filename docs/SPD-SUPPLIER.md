# SPD 供应商登录与接口鉴权记录

## 使用

打开「工作台 → SPD供应商」，在[供应商平台](https://spdhw.cmic.com.cn/spdhdi/)原版表单中登录。点击图片可刷新验证码。重新打开标签页时，助手会尝试恢复当前助手会话内的供应商身份。供应商账号和 SPD 内网账号分别登录。

## 自动重登

在本机 `config.json` 的 `supplier_account` 中填写 `username` 和 `password`，重启服务生效。配置文件以明文保存密码，应限制文件读取权限。两项同时留空可关闭自动重登。部署在局域网供其他电脑使用时，应通过 HTTPS 访问助手。

首次登录仍需填写原站验证码。已登录的供应商账号与配置账号一致时，业务接口返回 HTTP 401 会触发原站的会话重登流程。服务端更新鉴权信息和 Cookie 后，将原请求重试一次。同一助手会话的多个并发请求共用重登结果。超过 32 MiB 且无法重新读取的上传流需要手动重试。

主动退出、切换账号、助手会话失效均不会触发重登。平台拒绝重登或重试仍返回 401 时清除该供应商会话，回到手动登录。普通业务错误、HTTP 403 和网络故障不会触发自动重试。

## 原版流程

2026-12-26 核对了原站入口、主脚本 `app.4f3da159885d961ecd8e.js` 和登录页脚本 `0.dce5f584bf4425d6efe6.js`。下表的路径相对于供应商主机。

| 环节 | 原站请求 | 处理 |
| --- | --- | --- |
| 验证码 | `GET /platformService/sys/login/captcha` | 图片刷新时带随机查询串。已实测响应设置 `verCodeKey`，后续请求按 Cookie 作用域携带。 |
| 账号及验证码校验 | `POST /platformService/sys/login/checkUserLoginCodeWithVal` | 原站发送 `userLoginCode` 和 `verCode`，接收 `salt` 和 `randomCode`。 |
| 登录 | `POST /platformService/sys/login/login` | 原站生成 `userLoginCode`、`hash`、`rcode`、`passwd`。响应 `code` 为零且包含 `tag` 和用户对象 `data` 时保存登录状态。 |
| 加载权限 | `GET /platformService/permission/menuPageviewItemsConfig/getUserMenusByProjectCode/gyqx.spdhdi/{userId}` | 原站使用登录返回的用户 ID 加载可访问的菜单。 |
| 退出 | `GET /platformService/sys/login/exit` | 原站首次进入未登录页面也会发起该请求。等待退出完成后再加载验证码。 |

## 后续接口调用

| 参数 | 来源和生命周期 |
| --- | --- |
| `X-US` | 登录响应顶层 `tag`。原站用户对象中对应 `xus`。 |
| `X-APP-CODE` | 供应商应用标识 `gyqx.spdhdi`。 |
| `X-JS-HASH` | 原站对每次 POST 的原始请求 URL 和序列化数据拼接后计算 SHA-256，输出小写十六进制。无数据时只用 URL。代理保留原始请求体和校验头，本地路径前缀不参与计算。 |
| `Cookie` | 服务端按响应的 `Set-Cookie` 动态更新，遵循域、路径、安全标记和有效期。登录后的具体 Cookie 名称以平台实际返回为准。 |

后端通过 `Store.Supplier` 读取当前助手会话的供应商状态。独立的 JSON POST 请求可通过 `spd.SupplierPOST` 创建，再交给 `s.supplier.do` 统一处理鉴权、重登、重试和 Cookie 更新。内嵌页面由原站脚本生成 POST 校验值。页面使用的初始标识在重登后保持稳定，实际出站请求使用最新的 `X-US`。不要复用内网的 `X-AUTHORITY` 或内网 Cookie。

供应商状态随助手会话写入 AES-GCM 加密的 `.session` 文件。会话文件不保存供应商登录请求体、密码或图片验证码。配置密码仅由服务端读取。原站脚本在沙箱中运行，浏览器存储仅在该页面内有效。`X-Supplier-Frame` 是助手用于识别沙箱请求的临时会话票据，仅在助手会话有效期内使用，不传给供应商平台。

## 验证范围

真实平台已验证登录页加载和验证码刷新。登录提交、菜单加载、刷新恢复、会话隔离、退出、失效重登和并发重试使用模拟数据验证。未使用真实供应商账号验证登录后接口，未执行在途单据操作。
