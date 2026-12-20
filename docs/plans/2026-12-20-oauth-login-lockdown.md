# 第三方直接登录漏洞与自主注册封闭

## 背景与目标
公开 POST /api/github/login 和 /api/google/login 信任客户端邮箱并创建会话，存在账号冒用和绕过注册开关的问题。

## 方案设计
- 永久停用仅提交用户资料的两个直接登录接口，返回 HTTP 410，不查询或修改用户、不创建会话，记录明确的拒绝审计。
- 保留服务端标准 OAuth 授权码回调。旧前端 NextAuth 对接的快捷登录会失败，需另行迁移到标准 OAuth；不得保留邮箱直登兼容路径。
- 自主注册统一读取数据库 RegisterEnabled，缺失或数据库错误均关闭，不依赖进程缓存；密码、GitHub/Google 授权码回调及微信覆盖全部自主注册入口。
- 注册默认值改为关闭；管理员创建账号不受影响。
- 拒绝注册时显式标记审计失败。校验 OAuth 返回的身份标识非空，避免空值查询匹配任意用户。

## 影响范围
不做数据库 schema 变更。不改动线上账号或凭证。线上 RegisterEnabled 已为 false；部署所有实例后新代码生效。旧版本已经签发的会话与泄露的凭证不会因本修复自动撤销。

## 验证方式
隔离内存数据库和模拟第三方 HTTP 响应：检查两个旧入口伪造资料不产生会话/用户修改；注册关闭时所有自主注册路径无法新增账号；标准 OAuth 已有账号仍可登录；数据库异常时拒绝注册。执行 go build ./...、go vet ./... 及定向回归。

## 验证结果
- `TestLegacySocialLoginRejected`：两个入口对已有邮箱、新邮箱、空资料均返回 410，不发 Cookie，不改用户或凭证，审计标记失败。
- `TestSelfRegistrationClosedAcrossProviders`：数据库关闭、配置缺失、数据库错误时，密码、GitHub、Google、微信均拒绝新增账号，即使进程缓存仍为开启。
- `TestStandardOAuthExistingAccountWithRegistrationClosed`：GitHub/Google 标准回调允许已有启用账号，拒绝禁用及删除账号。
- `TestOAuthProviderInvalidResponseRejected`：拒绝非成功响应、空凭证、空身份。
- 以上定向测试、`go build ./... && go vet ./...` 和 `git diff --check` 均通过。
- 尚未部署；未修改关联前端仓库，未轮换既有凭证或清除历史第三方绑定。
