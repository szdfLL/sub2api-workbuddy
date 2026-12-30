# WorkBuddy 接入

这是 sub2api 的非官方 WorkBuddy 直连适配，不需要单独运行其他网关。只使用自己获得授权的账号，遵守服务商的使用要求。上游协议可能变更，部署前请用自己的账号测试。

## DSH 专用入口

在「API 密钥」页点「复制 DSH · WorkBuddy 地址」。在 DeepSeek Harness 的 OpenAI 兼容供应商中选择 Chat Completions，填入 `https://你的域名/dsh/v1`，密钥使用本站 WorkBuddy 分组或通用分组的 Key。反向代理如果仅转发了 `/v1/`，还需要向同一个后端转发 `/dsh/v1/` 并关闭流式缓冲。

- `GET /dsh/v1/models`：获取可选模型。通用分组仅显示 WB 别名；升级后重新扫描并保存，选择 `_cn` 或 `_gl`。普通 WorkBuddy 分组使用原模型名。
- `POST /dsh/v1/chat/completions`：支持流式及非流式，复用分组权限、计费和账号池。只接受 WorkBuddy，不提供 Responses 或 Messages。
- 该入口针对 DSH 处理工具选择、工具参数结构及多轮推理字段。协议参考 [dsh-connect-workbuddy](https://github.com/dingminhua/dsh-connect-workbuddy/blob/main/src/upstream.ts)。这是服务端兼容入口，不需要安装该插件，也不会读取客户端本地 WorkBuddy 登录凭证。

## 配置

1. 从修改后的源码重新构建前后端。若使用 Docker，请在仓库根目录执行 `docker build -t sub2api-workbuddy:local .`，将现有部署的应用镜像换为此本地镜像，保留数据库和 Redis 配置。直接使用原项目的预构建镜像不会包含此适配。升级前备份数据库，首次启动时由迁移 `255_workbuddy_contributions.sql` 创建贡献记录表。
2. 在管理后台创建 **WorkBuddy** 分组，再到账号管理添加 **WorkBuddy** 账号。选择国内版或国际版，使用下方的网页授权，或手动填写对应区域的 **Access Token**（不带 `Bearer ` 前缀）、可选 UID 和 **Refresh Token**。手动接入企业账号时还要填写企业 ID。
3. 将账号绑定至该分组。同步上游模型并选择当前账号可用的模型，或配置模型映射。例如客户端固定请求某个模型名时，将该名称映射到账号实际可用的模型 ID。未配置时，`/v1/models` 提供静态候选，并不代表账号有权限。建议不同区域使用独立分组。
4. 在账号列表测试一个已开通的模型。若启用了自定义上游域名白名单，在 `security.url_allowlist.upstream_hosts` 中放行所选的 `www.workbuddy.cn` 或 `www.workbuddy.ai`。
5. 给客户端创建绑定到该组的 **sub2api API Key**。不要把 WorkBuddy 令牌交给下游。若启用计费，在渠道中核对模型单价；上游返回的 Token 用量按 sub2api 现有计费规则处理，不是 WorkBuddy 积分余额。

## 用户贡献账号

用户在 **个人设置 → 贡献 WorkBuddy 账号** 点击国内版或国际版的「网页授权并共享账号额度」，保留原页面并在官方页面完成授权。原页面会自动提交贡献。网站会保存授权凭证，贡献成功后账号立即启用，站内请求会消耗该账号的 WorkBuddy 额度。仅提交有权共享的账号。

- 后端从当前用户的短期授权会话读取身份，不接受客户端指定贡献人、UID、令牌、代理、分组或积分。用户授权与管理端授权不能互用。
- 同一区域、同一官方 UID 只奖励一次，不按企业或令牌分别计算。查重包含暂停调度的账号。已发放的奖励在账号删除后仍保留，重新提交不再发奖。若同区域存在无 UID 的旧账号且没有已查询的身份快照，暂停该区域的新贡献，请管理员先在「账号管理 → 用量 → 查询」补齐身份。
- 账号、贡献记录与调度通知在同一数据库事务内写入。成功入池后贡献者获得 **1 贡献积分**，独立于站点余额和 WorkBuddy 积分。个人设置展示累计值。仅授权、取消、重复或写入失败不发奖。
- 新账号名称为 `WB-区域 · UID`，默认开启调度，无需管理员再次启用。账号不自动绑定分组。用户不能从贡献入口读取号池凭证。

## 管理员网页授权登录

这是管理员绑定上游账号的入口，不是下游用户登录 sub2api 的方式。

1. 在新增或编辑 WorkBuddy 账号时，先选择区域和可选代理，点击 **WorkBuddy 网页授权登录**，再点击 **打开 WorkBuddy 官方授权页**。不要将授权链接分享给他人。
2. 在官方页面完成登录并确认。保留后台表单，页面每 3 秒检查一次授权状态。登录成功后核对昵称、UID 和企业 ID，确认是要绑定的账号。编辑已有账号时，保存会替换原有凭证。
3. 自发起授权起 15 分钟内保存账号。需要自动续期时，在上游提供刷新令牌的情况下勾选自动刷新。保存后可同步模型、查询积分并测试调用。若账号之前已标为异常，请确认测试正常后恢复调度。

授权依赖 Redis，不需要自行配置回调地址。浏览器获得短期会话 ID，令牌由服务端获取和保存。切换区域或代理时需重新授权。取消绑定只停止本次操作，不会撤销已授予上游的权限。若票据已过期、已被使用或提交后保存失败，请重新授权。

管理员接口：`POST /api/v1/admin/cn-providers/workbuddy/login/start` 传 `region`（`cn` 或 `global`）、可选 `proxy_id`，编辑时另传 `account_id`。用返回的 `session_id` 调用同路径下的 `poll` 或 `cancel`。返回 UID 后，将会话 ID 作为 `credentials.workbuddy_login_ticket` 随对应区域的账号表单提交。票据仅供发起授权的管理员在对应账号上使用一次。

## 账号维护

先在账号列表的「用量」列点**查询**，核对昵称、UID、积分和套餐。查询不会签到或刷新令牌。个人账号可点**签到**，保存过 Refresh Token 的账号可点**刷新令牌**。操作可能部分成功，错误时可能仍显示上次成功的值，请展开详情确认查询时间。

以下开关均默认关闭，按账号单独开启。自动任务依赖 Redis 和全局 `gateway.cn_providers.balance_check_enabled`。启动后等待一个检查周期，间隔由 `balance_check_interval_minutes` 控制（默认 10 分钟）。只扫描激活且未过期的账号。

- **每日自动签到**：国内版和国际版个人账号按 UTC+8 日期检查。仅当身份匹配、活动开启、明确未签时才领取；已签到或活动不可用时当天不再自动领取。企业账号不签到。能否领取、奖励多少由上游决定。
- **自动刷新**：首次不知道有效期时会主动轮换，以后在到期前 30 分钟内检查。刷新令牌可能只能用一次，不要让多个账号、服务或客户端共用一组令牌。失败或响应缺少有效期时暂停自动刷新，先核实凭证再手动操作。更换区域须提交新 Access Token；替换 Access Token 时未提供新的 Refresh Token 将移除旧值。
- **定期查询积分**：个人账号读取积分包汇总，企业账号读取成员用量。确认耗尽后临时停调；恢复正余额或无限额度后，解除由余额检查设置的暂停。查询失败、积分数据缺失不当成零余额。只手动查询不会触发停调。

## 计费与限制

下游费用按 sub2api 原有用量及定价规则处理。非简易模式下，网关在请求 WorkBuddy 前检查映射后的模型是否能解析到价格；缺少 Token 价卡时返回 HTTP 400，请在分组或渠道明确配置模型单价。预检不保证上游一定返回完整的 usage，设置为零的价格也不是缺价。建议先做一次小请求，对照用量日志中的输入、输出 Token 和实际扣费再开放分组。

**上游积分与下游金额分开计算**。当前没有自动换算积分单价、同步官方倍率、逐请求积分流水、逐包到期预警、成长任务或 WorkBuddy 专有工具。网页授权、账号维护和计费路径有模拟测试，未使用真实账号验证上游接口或实际扣款。

## 验证

以下为 Bash 示例，先设置 `SUB2API_URL`（站点根地址，不带尾斜杠）、`SUB2API_KEY` 和 `MODEL`（分组中的模型名）。

```bash
curl -sS "$SUB2API_URL/v1/models" -H "Authorization: Bearer $SUB2API_KEY"

curl -N "$SUB2API_URL/v1/chat/completions" \
  -H "Authorization: Bearer $SUB2API_KEY" \
  -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"你好\"}],\"stream\":true}"
```

也可使用 `POST /v1/messages` 和 `POST /v1/responses`。三种入口都通过上游 `POST /v2/chat/completions` 转发，非流式请求由网关合并 SSE。模型同步使用 `GET /v3/config`。工具、图片和推理能力取决于实际模型。

## 排查模型同步失败

新增账号预览和已保存账号同步都请求对应区域的 `GET /v3/config`，不会拿预设模型冒充账号可用模型。网页授权预览使用当前管理员的临时会话，不消耗保存票据。手动填写令牌时预览使用表单选定的代理。

网络中断、响应截断和部分临时 HTTP 错误最多重试一次，每次最多 9 秒；不会跨区或绕过账号代理。模型 ID 同步成功但提示能力信息不完整时，先检查白名单并保存，再测试具体模型。

1. 按同步时间查看应用日志中的 `sync_upstream_models_failed`，核对 `region`、`using_proxy`、`upstream_status` 和 `reason`。不要分享请求体、令牌、Cookie 或登录票据。
2. 管理接口返回 HTTP 424 表示应用执行了同步，但上游目录未能获取；看消息里的实际 HTTP 状态或业务码。401/403 先核对授权、区域和权限，429 稍后再试。上游状态 0 表示未记录到非成功的 HTTP 状态，请结合错误原因判断。
3. 浏览器仍显示 Cloudflare 错误页时，记录 Network 中的状态码、时间和 Ray ID，与同一时间的应用及反代日志对照。若应用未收到请求，请检查站点入口与反代到应用的连接；不要仅凭该页面判定 WorkBuddy 账号失效。

## 管理 API 字段

平台为 `workbuddy`，类型为 `apikey`。在 `credentials` 中用 `api_key` 保存 Access Token，`account_mode` 取 `cn`（默认）或 `global`，可选 `workbuddy_uid`、`workbuddy_enterprise_id`、`model_mapping`。上游协议固定为 `chat_completions`，域名由区域决定，不使用自定义 `base_url`。

可选 `refresh_token`；三个布尔开关为 `workbuddy_auto_checkin`、`workbuddy_auto_refresh`、`workbuddy_auto_balance`。编辑时省略密钥表示保留，显式传空字符串可删除 Refresh Token（同时关闭自动刷新）。账号列表用 `credentials_status.has_refresh_token` 表示是否已保存。

管理员接口：`POST /api/v1/admin/cn-providers/accounts/:id/workbuddy/:action`，无需请求体。操作为 `usage`（查询）、`checkin`（签到）或 `refresh`（刷新令牌）。返回维护快照并保存到 `extra.workbuddy_usage`，不返回令牌。检查 `profile_error`、`balance_error`、`checkin_error`、`refresh_error` 判断各步骤是否成功。快照时间戳为 Unix 秒。

## 致谢

协议依据：[yreidev/workbuddy2api-panel 的客户端协议对照](https://github.com/yreidev/workbuddy2api-panel/blob/2e1ab55/docs/official-client.md) 和 [网关说明](https://github.com/yreidev/workbuddy2api-panel/blob/2e1ab55/docs/gateway.md)。本适配在 sub2api 现有网关上独立实现，并非 WorkBuddy 官方产品。
