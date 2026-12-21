# 管理接口 Bearer 令牌签发

## 目标

`POST /api/user/token` 原先仅使遗留令牌失效，个人设置仍展示生成令牌入口。恢复从该入口签发可以调用管理接口的 Bearer 令牌，沿用服务端会话的过期、吊销、实时权限校验与二次验证规则。

## 行为

- 完成强认证后，`POST /api/user/token` 返回 `data` 字符串令牌，以及 `expires_at`、`idle_timeout_seconds`、`step_up_seconds`。
- 数据库仅保存令牌 SHA-256 哈希，通过 `user_sessions.management_token` 区分管理令牌和浏览器登录会话；AutoMigrate 自动新增该字段。
- 每个用户保留一个有效管理令牌。新建令牌、吊销旧管理令牌、更新遗留凭据在同一事务中完成；失败时旧令牌继续有效。更新用户行串行化同一用户的并发轮换。
- 轮换保留浏览器会话；改密、禁用、删除等原有会话吊销流程同时覆盖管理令牌。旧静态 AccessToken 继续拒绝认证。
- 签发事务再次校验来源会话有效且处于强认证窗口，新令牌继承来源的强认证时间，不能通过反复轮换延长二次验证窗口。
- 管理员令牌空闲 30 分钟、绝对 8 小时；普通用户令牌空闲 2 小时、绝对 24 小时。所有敏感操作继续要求 5 分钟内完成强认证。
- ezlinkai-web 展示、复制管理令牌及期限，并确认旧令牌失效的影响。代理不再把 GET 转成 POST，GET 返回 405，令牌响应设置 `Cache-Control: no-store`。共享代理优先转发调用方的 Bearer，未携带 Bearer 时继续使用 NextAuth 登录会话；显式失效令牌不回退到浏览器身份，认证请求和响应禁止缓存。

## 调用方式

先使用登录会话完成 `POST /api/user/reauth`（密码及启用 MFA 时的 `totp_code`），然后调用 `POST /api/user/token` 获取 `data`。

```sh
curl "$API_BASE_URL/api/user/self" \
  -H "Authorization: Bearer $MANAGEMENT_TOKEN"
```

`API_BASE_URL` 可使用 one-api 服务地址，或 platform 上由共享 ApiHandler 代理的管理接口地址。敏感操作超出二次验证窗口时，以同一管理令牌调用 `POST /api/user/reauth` 后再重试；令牌绝对过期或空闲过期后需重新登录签发。

## 验证

已通过以下检查：

- `go test ./controller ./middleware ./model -run 'TestManagementToken|TestActivatePendingSession|Test.*[Ss]ession|TestLogin' -count=1`，覆盖 Bearer 调用、角色权限、同令牌轮换、旧令牌失效、浏览器会话保留、其他用户隔离、过期拒绝、强认证窗口继承与事务失败回滚。
- `go build ./...` 与 `go vet ./controller ./middleware ./model`。
- ezlinkai-web 的 `node --test tests/api-handler.test.cjs`，4 项代理测试通过；覆盖外部 Bearer、失效令牌不回退、浏览器会话兼容与 GET 不触发签发。
- ezlinkai-web 的 `tsc --noEmit --incremental false`、修改文件的 Next lint 与 Prettier 检查。

代码尚未部署，需要同时更新后端与前端。
