# WorkBuddy 接入

这是 sub2api 的非官方 WorkBuddy 直连适配，不需要单独运行其他网关。只使用自己获得授权的账号，遵守服务商的使用要求。上游协议可能变更，部署前请用自己的账号测试。

## 配置

1. 从修改后的源码重新构建前后端。若使用 Docker，请在仓库根目录执行 `docker build -t sub2api-workbuddy:local .`，将现有部署的应用镜像换为此本地镜像，保留数据库和 Redis 配置。直接使用原项目的预构建镜像不会包含此适配。无需增加数据库字段。
2. 在管理后台创建 **WorkBuddy** 分组，再到账号管理添加 **WorkBuddy** 账号。选择国内版或国际版，填写对应区域的 **Access Token**（不带 `Bearer ` 前缀）。可选填用户 UID，企业账号填写对应企业 ID。令牌过期后手动更新；如果账号已被标为异常，更新后重新测试并恢复调度。
3. 将账号绑定至该分组。同步上游模型并选择当前账号可用的模型，或配置模型映射。例如客户端固定请求某个模型名时，将该名称映射到账号实际可用的模型 ID。未配置时，`/v1/models` 提供静态候选，并不代表账号有权限。建议不同区域使用独立分组。
4. 在账号列表测试一个已开通的模型。若启用了自定义上游域名白名单，在 `security.url_allowlist.upstream_hosts` 中放行所选的 `www.workbuddy.cn` 或 `www.workbuddy.ai`。
5. 给客户端创建绑定到该组的 **sub2api API Key**。不要把 WorkBuddy 令牌交给下游。若启用计费，在渠道中核对模型单价；上游返回的 Token 用量按 sub2api 现有计费规则处理，不是 WorkBuddy 积分余额。

## 验证

以下为 Bash 示例，先设置 `SUB2API_URL`（站点根地址，不带尾斜杠）、`SUB2API_KEY` 和 `MODEL`（分组中的模型名）。

```bash
curl -sS "$SUB2API_URL/v1/models" -H "Authorization: Bearer $SUB2API_KEY"

curl -N "$SUB2API_URL/v1/chat/completions" \
  -H "Authorization: Bearer $SUB2API_KEY" \
  -H 'Content-Type: application/json' \
  -d "{\"model\":\"$MODEL\",\"messages\":[{\"role\":\"user\",\"content\":\"你好\"}],\"stream\":true}"
```

也可使用 `POST /v1/messages` 和 `POST /v1/responses`。三种入口都通过上游 `POST /v2/chat/completions` 转发，非流式请求由网关合并 SSE。模型同步使用 `GET /v3/config`。工具、图片和推理能力取决于实际模型。此适配不提供网页登录、自动刷新、签到、积分查询或 WorkBuddy 专有工具。

## 管理 API 字段

平台为 `workbuddy`，类型为 `apikey`。在 `credentials` 中用 `api_key` 保存 Access Token，`account_mode` 取 `cn`（默认）或 `global`，可选 `workbuddy_uid`、`workbuddy_enterprise_id`、`model_mapping`。上游协议固定为 `chat_completions`，域名由区域决定，不使用自定义 `base_url`。

## 致谢

协议依据：[yreidev/workbuddy2api-panel 的客户端协议对照](https://github.com/yreidev/workbuddy2api-panel/blob/2e1ab55/docs/official-client.md) 和 [网关说明](https://github.com/yreidev/workbuddy2api-panel/blob/2e1ab55/docs/gateway.md)。本适配在 sub2api 现有网关上独立实现，并非 WorkBuddy 官方产品。
