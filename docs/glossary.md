# 术语表

> 用途：统一我们交流时的用词。一个概念只用一个叫法；「别说」列里的词不再用来指这个概念。
> 「代码名」是代码、接口、存储里用的英文名，取自 `specs/001-skeleton-login/`。
> 只收已经逐条确认过的术语。目前范围：里程碑 1、里程碑 2、里程碑 3。
> 里程碑 2 的代码名是提议值，以对应 spec 定稿为准。

## 人与身份

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| Telegram 账号 | `tg_id`（Telegram 用户 ID） | Telegram 那边的一个人，用 Telegram 用户 ID 标识，不管登没登录过 | |
| 用户 | `User` / `users` | 至少换取过一次会话、数据库里有一行的人 | 账户、会员 |
| Root | `is_root`、`auth.root_ids` | Root 用户：能修改所有系统设置的用户。由配置里列出的 Telegram 用户 ID 决定，每次请求时判定，不入库 | 管理员、超管 |

## 登录

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 登录请求 | `LoginRequest`，Valkey `rg:login:{id}` | 一次登录尝试，网页点「用 Telegram 登录」时创建。5 分钟过期，只能成功换取一次会话 | 登录票据、ticket |
| 登录浏览器 | | 创建这次登录请求的浏览器，只有它能换取会话 | 原浏览器 |
| Bot登录令牌 | link token，存 `link_hash` | 登录链接里 `?start=` 后面的随机串。看到它只能打开登录请求，拿不到会话 | start 参数、登录令牌 |
| 登录链接 | `deep_link` | `https://t.me/<bot 用户名>?start=<Bot登录令牌>`。网页上的按钮和二维码都是它 | 跳转链接、深链 |
| 登录会话 | browser secret，存 `browser_hash`；放在 `rg_login` Cookie 里 | 只交给登录浏览器的随机串，用来轮询和换取会话 | 浏览器令牌、单说「密钥」 |
| 登录验证码 | `digits` | 网页上显示的两位数（10–99）。bot 给出三个数字按钮，只有一个和它相同 | 配对数字、确认码 |

## 会话

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 会话 | `Session` / `sessions` | 一个浏览器上的一次登录状态，存在数据库里。30 天不用就过期，每用一次就往后顺延 | 登录态 |
| 用户设备 | 界面用词，代码里就是 `Session` | 给用户看的「会话」。界面上说用户设备，代码里和交流时说会话，两者一一对应 | 单说「设备」、终端、客户端 |
| 会话令牌 | `rg_session` Cookie 的值；数据库存 `token_hash` | 证明「我就是这个会话」的随机串，拿到它就等于登录了 | 单说 token、session id |
| 会话 ID | `sessions.id` | 会话的公开编号，用于用户设备列表和退出单台设备，不能用来鉴权 | 设备 ID |

## 群

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 群 | `Group` / `groups` | bot 进过的 Telegram 群或超级群，用群内部ID 标识。频道不算群 | 聊天、chat、单说「会话」 |
| 群内部ID | `groups.id` | 本系统给群分配的编号，群迁移时不变。群内页面和接口的地址用它 | 群号、群编号 |
| 群 ID | `chat_id` | Telegram 的群 ID。普通群升级为超级群时会变，所以算可刷新的群信息，不用来标识群 | 群号 |
| 在群状态 | `bot_status`：`present` / `left` | bot 现在是否在这个群里。界面上显示「bot 在群内 / bot 不在群内」 | 在线、激活 |
| 服务中 | `serving`（推导，不入库） | 群服务状态之一：bot 在群内、且没有被 Bot加群白名单拦下，不看 bot 是不是群管理员。只有服务中的群的消息会被处理，否则为「未服务」 | 启用（留给蓝图）、激活、可处理 |
| 拉入者 | `added_by` | 把 bot 拉进群的 Telegram 账号 | 邀请人 |
| 群迁移 | `migrate_to_chat_id` | 普通群升级为超级群、群 ID 改变的那一次事件。原有数据和 Bot加群白名单条目随之迁到新 ID | 单说「群升级」来指我们这边的处理 |
| 群提示语言 | `groups.prompt_locale`；默认值来自配置 `groups.default_locale` | bot 在群里发提示用的语言。每个群一个，群主在群首页修改；没设置时用配置里的默认语言 | 群语言、单说「语言」 |
| 离群数据保留期 | `groups.retention_after_left` | bot 不在群内超过这个时间后，删除该群的数据。默认不删除 | |

## 准入

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 实例准入模式 | `instance_access_mode`：`open` / `allowlist` | 整个实例的开关：**开放模式**或**白名单模式**。存数据库，由 Root 在网页上切换，不放配置文件 | 单说「准入模式」、访问模式、私有模式 |
| Bot加群白名单 | `group_allowlist` | 允许 bot 工作的群 ID 集合。条目可以先于 bot 进群存在（Root 直接填群 ID） | 单说「白名单」、允许列表、信任群 |
| Bot准入申请 | `AdmissionRequest`，状态 `pending` / `rejected` | 白名单模式下 bot 被拉进非白名单群时记下的一条：群 ID、群名、拉入者、首次与最近时间、次数。同一个群只占一条 | 单说「申请」、工单 |
| 准入待批准列表 / 准入已拒绝列表 | 界面用词，对应两种状态的 Bot准入申请 | 批准后申请转为 Bot加群白名单条目；撤销拒绝后回到准入待批准列表 | 待审核、黑名单 |
| 退群提示 | `groups.leave_notice` | 退出非白名单群之前在群里发的一句话。配置开关，默认开 | |
| 登录权限 | `authz.Eligible(...)` | 在当前实例准入模式下这个人能否登录。bot 里确认登录时判断，之后每次请求复查；失去登录权限则会话失效 | 登录资格、白名单用户 |

## 群管理与权限

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 群管理类型 | `GroupAdminType`：`owner` / `admin` | 用户在某个群里的管理身份：**群主**或**群管理员**。Root 不是群管理类型。泛指两者时直接说「群主或群管理员」 | 群角色、单说「角色」、单说「管理员」 |
| 群管理名单 | `group_admins` | bot 为每个群保存的群主与群管理员名单。「我的群」和权限判断只查它 | 管理员名单、管理员缓存、成员表 |
| 群管理名单刷新间隔 | `groups.admin_refresh`，默认 5m | 群管理名单距上次同步超过这个时间，下次访问该群时重新拉取 | 名单过期、缓存时间 |
| 刷新群信息 | 群操作 `group.info.refresh` | 群主（和 Root）在群首页向 Telegram 刷新群名、群类型、群管理名单，并补上漏掉的群迁移。每个群 1 分钟冷却 | 手动刷新、同步群 |
| 群操作 | `GroupAction`，如 `group.view` | 一项需要按群管理类型判断的操作 | 权限点 |
| 权限表 | `authz` | 「群操作 → 允许的群管理类型，加一个可选的群开关」的表，所有判断的唯一入口。群开关打开时，群管理员也能做这项群操作 | ACL、规则表 |

## LLM上游

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| LLM上游 | `internal/llmupstreams`；`LLMUpstreamRef{Kind, ID}` | 节点能选的、发出决策调用的地方，泛指平台LLM上游和群自带LLM上游 | 渠道、单说「上游」 |
| 平台LLM上游 | `LLMUpstream` / `llm_upstreams` | Root 建的 LLM上游，带平台密钥和模型预设，所有群可用 | 平台渠道 |
| LLM上游协议 | `protocol`：`jev` / `openai-compatible` / `anthropic-compatible` | LLM上游说的接口格式 | 渠道协议 |
| LLM 协议 | `openai-compatible`、`anthropic-compatible` | 两种大模型协议的合称，与 `jev` 区分。不确定、作答方式只在 LLM 协议上有 | LLM 渠道 |
| LLM上游模板 | `LLMUpstreamTemplate` / `llm_upstream_templates` | Root 建的「名称 + LLM上游协议 + base URL」，不带密钥。群自带密钥只能发往模板里的地址 | 渠道模板 |
| 群自带LLM上游 | `GroupLLMUpstream` / `group_llm_upstreams` | 一个群基于LLM上游模板建的LLM上游，恰好一把群自带密钥，只属于这个群 | 群自带渠道、群渠道 |
| 平台密钥 | 密钥类型 `platform` | Root 填在平台LLM上游上的密钥 | |
| 群自带密钥 | 密钥类型 `group` | 群自带LLM上游上的那把密钥 | |
| BYOK | 界面用词 | 网页上标在群自带LLM上游上 | |
| 群自带LLM上游数量上限 | 实例设置 `llm_upstreams.group_limit` | 每个群最多能建多少个群自带LLM上游，所有群共用一个值 | |
| 加密密钥 | `secrets.key`（`RULEGRAM_SECRETS_KEY`） | 配置里用来加密平台密钥和群自带密钥的那一把，不支持更换；丢了只能 `rulegram secrets reset` | |
| 模型预设 | `LLMUpstreamPreset` / `llm_upstream_presets`；接口里是 `preset_id` | 属于一个平台LLM上游的「显示名 + 模型 ID + 额外请求参数」 | |
| 额外请求参数 | `extra_params` | 原样并进发给LLM上游的请求体的一个 JSON 对象 | |
| 受保护的字段 | `llmclient.ProtectedFields` | 额外请求参数里不能出现、总由程序写入的字段 | |
| 群LLM上游页 | 界面用词；`/groups/:groupId/llm-upstreams` | 群里查看和管理LLM上游的页面 | 群渠道页 |
| 测试连接 | `TestLLMUpstream`、`TestLLMUpstreamTemplate`、`TestGroupLLMUpstream` | 用已保存的设置向LLM上游列一次模型，看接不接得通 | |
| 上游调用封装 | `llmupstreams.Invoke` | 所有发往LLM上游的决策调用的唯一入口 | |
| 决策调用 | `Invoke` / `llmclient.Decide` | 上游调用封装唯一的一种调用：一段内容加一组问题，拿回每个问题的答案 | |
| 是 / 否题、选项题 | `yes_no`、`choice` | 问题的两种类型 | |
| 不确定 | `uncertain` | LLM 协议下每个问题多出来的一个答案 | |
| 作答方式 | `structured`、`tool` | LLM 协议交回答案的两种办法：结构化输出、不强制的工具调用 | |
| 用量记录 | `UsageRecord` / `usage_records` | 每个真的发出去的请求留下的一行 | |

## 运行与部署

| 术语 | 代码名 | 定义 | 别说 |
|---|---|---|---|
| 程序运行角色 | `app.roles` / `--roles`：`http`、`bot`、`worker` | 程序里能单独开关的三个部分：HTTP 接口、bot、任务执行器，默认三个都开 | 单说「角色」、服务、模块 |
| 客户端 IP | `internal/clientinfo` 得出，存进 `sessions.ip` | 按可信代理规则得出的 IP：只有直接连接来自可信代理时，才采信转发头里的地址，否则用直接连接的地址 | 真实 IP、来源 IP、单说「IP」 |
