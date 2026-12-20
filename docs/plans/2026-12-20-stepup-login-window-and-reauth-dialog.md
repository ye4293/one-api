# 登录即开 step-up 窗口与前端全局 reauth 弹窗

## 背景与目标
`e9d767c9` 引入 step-up 后，`setupLogin` 创建会话时把 `stepUp` 硬编码为 `false`：管理员即使刚用密码 + TOTP 登录完成强认证，新会话的 `step_up_at` 仍为 0，登录后第一个敏感写操作（如删除 API Key）立即返回 403 `reauth_needed`。前端 ezlinkai-web 仅在改密表单里调用 `/api/user/reauth`，删除 key 等操作没有任何 reauth 提示，管理员只看到一条莫名的 403。

目标：
- 已完成密码 + TOTP 强认证的正式登录会话，登录时即开启 5 分钟 step-up 窗口。
- 前端对任意接口的 step-up 403 统一弹出密码 + TOTP 验证框，通过后自动重放原请求。

## 方案设计
1. **后端 `controller/user.go` `setupLogin`**：`stepUp := !pendingMFA && c.GetBool("mfa_verified")`，传给 `model.CreateUserSession`。
   - 管理员密码 + TOTP 登录、已启用 MFA 的普通用户密码 + TOTP 登录：开启窗口。
   - 未绑定 MFA 的 pending 会话、OAuth 补验会话：`pendingMFA=true`，不开启窗口，行为不变。
2. **前端共享模块 `app/lib/stepup.ts`**：
   - 维护全局 reauth 状态（open / listeners / 等待结果的 Promise），多个请求同时 403 时共享一次弹窗与验证结果。
   - `extractReauthPayload` 同时识别后端原始响应与 Next.js 代理包装的 `{ error: { reauth_needed: true } }`。
   - 在客户端加载时给 `window.fetch` 加拦截器：遇到 step-up 403 → 弹窗 → 验证成功后用原始 fetch 重放原请求（Request 先 clone）。
3. **前端 `app/lib/clientFetch.ts`**：axios 响应拦截器遇到 step-up 403 时调用 `requestReauth()`，验证通过后带 `_stepUpRetried` 标记重放原请求，防循环。
4. **前端 `components/layout/reauth-dialog.tsx`**：密码 + TOTP 弹窗，提交 `POST /api/user/reauth`；挂载在 `components/layout/providers.tsx` 全局 Provider 内。

## 影响范围
- 后端仅影响登录时会话的 `step_up_at` 初值，不改鉴权、MFA、会话超时逻辑，无数据库迁移。
- 前端覆盖所有经过 `clientFetch` 与直接 `window.fetch('/api/...')` 的调用（如 `sections/token/tables/cell-action.tsx` 删除 key）；不改各业务调用方的错误处理。

## 验证方式
- 后端：`go build ./... && go vet ./...`；新增 `controller/login_stepup_test.go` 覆盖 MFA 登录开窗口、pending 会话不开窗口、已启用 MFA 普通用户开窗口；`go test ./middleware/ ./common/ ./controller/ -run 'TestLogin'` 通过。
- 前端：`./node_modules/.bin/tsc --noEmit` 退出码 0。
