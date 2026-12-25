# madoumaki

自托管的 Telegram 反广告 bot，单个 Go 二进制加 Vue 3 管理面板。

## 本地开发

需要 Go、Node.js（带 corepack）、pnpm，以及带 compose 的 Docker 或 Podman。

```bash
make dev          # 第一次运行时从 config.example.toml 生成 dev.toml 后退出，填写 auth.root_ids
export MADOUMAKI_TELEGRAM_TOKEN=<bot token>
make dev          # 起 Valkey、后端和 Vite；加 PG=1 改用 PostgreSQL
```

生成 `dev.toml` 时会用 `openssl rand -base64 32` 生成一把加密密钥，写在 `[secrets]` 的 `key` 下。已有的 `dev.toml` 不会被改动，要手动补上：

```toml
[secrets]
key = "<openssl rand -base64 32 的输出>"
```

常用命令：`make test`、`make test-integration DB=sqlite|postgres`、`make gen`、`make audit`。

## Compose 部署

```bash
cp deploy/.env.example deploy/.env   # 填写必填项
docker compose -f deploy/compose.yaml up -d --build
docker compose -f deploy/compose.yaml ps   # madoumaki 应显示 healthy
```

默认使用 SQLite，数据存放在 `data` 卷的 `/data/madoumaki.db`。改用 PostgreSQL：在 `.env` 中设置 `POSTGRES_PASSWORD`、`MADOUMAKI_DATABASE_DRIVER=postgres` 和 `MADOUMAKI_DATABASE_DSN`，然后加上 `--profile pg` 启动。

`MADOUMAKI_SECRETS_KEY` 必填（或写在配置文件 `[secrets]` 的 `key` 下，配置文件里有值时以它为准、忽略环境变量），用 `openssl rand -base64 32` 生成，不论开了哪些运行角色都要设。它是加密密钥，用来加密保存在数据库里的平台密钥、群自带密钥和用户 bot 的 token，不支持更换，请另行备份。

`deploy/compose.yaml` 给 `madoumaki` 设了 `stop_grace_period: 180s`。worker 角色关闭时要等正在执行的任务做完，最长 2 分 40 秒（任务总超时 2 分钟，加上等执行位最多 30 秒，再加 10 秒）；Docker 默认 10 秒后就强杀，强杀时这些任务不会再执行，对应的消息就漏掉了。自己写 Compose、systemd 或 k8s 的编排时，把停止等待调到 180 秒以上。

### 蓝图的执行

群里的普通消息和成员入群由 bot 角色收下、放进 Valkey 上的队列，worker 角色按蓝图组和蓝图的顺序执行蓝图。只开 bot 不开 worker 时，任务在队列里等，worker 起来后再执行。`worker.concurrency` 是同时执行的任务数，默认 10。

决策调用失败时按 `[llm]` 的 `max_retries`（默认 2，范围 0–5）重试，第一次重试前等 `retry_backoff`（默认 1s，范围 100ms–30s），之后每次翻倍。升级后默认就会重试 2 次，不想要就把 `llm.max_retries` 设成 0。

平台LLM上游的最大并发不要比 `worker.concurrency` 小太多：等并发位的任务一直占着任务执行器的位，别的任务只能排队。

任务从入队到开始执行超过 `queue.max_wait`（默认 10m，范围 1m–55m）就不执行，执行日志里记「过期放弃」。上限比任务暂存的 1 小时短，否则过期的任务记不下这条执行日志。

- **隐私模式**：bot 在 BotFather 里开着隐私模式时，只收得到命令和回复它的消息，蓝图基本不会执行。到 BotFather 用 `/setprivacy` 关掉，或者把 bot 设为群管理员。开着时启动日志有一条警告，Root 登录后首页顶部也有提示。
- **成员入群**：Telegram 只把成员状态的变化发给群管理员，所以 bot 要是群管理员，成员入群的蓝图才会执行。

### 群服务 bot

每个群选一个群服务 bot 替它执行蓝图：用户自己在 BotFather 建、登记到「我的 bot」里的用户 bot，或者本实例 bot（就是主 bot）。主 bot 仍负责网页登录、bot 登记、登记群和刷新群信息。登记 bot 是把 BotFather 发来的 token 消息转发给主 bot；只认 BotFather 转发来的消息，BotFather 的 Telegram 用户 ID 由 `telegram.botfather_id`（环境变量 `MADOUMAKI_TELEGRAM_BOTFATHER_ID`）设，默认 `93372553`，一般不用改。

用户 bot 必须专门给 madoumaki 用：别处也在收它的更新或它设了 Webhook 时，它会被标成被占用、停止服务。

多个进程都开了 `bot` 角色时，同一时间只有一个进程收更新（主 bot 和所有用户 bot），由 Valkey 上的租约决定；它停掉后别的进程在几十秒内接手。Root 在「用户 bot」页顶上看得到现在是哪个进程在收。

### 图片目录

存下来的图（执行链里的图片）放在图片目录，配置项是 `[images]` 的 `dir`，环境变量 `MADOUMAKI_IMAGES_DIR`。这一项没有默认值，不写就启动不了。`deploy/compose.yaml` 把 `images` 卷挂在 `/data/images`，并用环境变量把图片目录设成它。

运行角色拆成多个进程时，两边要挂同一个 `images` 卷：worker 角色写图、执行清理任务，http 角色读图、执行试跑。带 worker 角色的进程启动时要求图片目录可写，否则拒绝启动；只开 http 角色时只读即可。

存下来的图放在各群共享的图片池里：同一个 Telegram 文件只存一份，再次出现时直接用，不重新下载。每个群只看得到自己的执行碰到过的图；图留多久只看开了图片存储的群还要不要。

图片的文件名区分大小写，所以图片目录所在的文件系统也要区分大小写。带 worker 角色的进程启动时会检查，不区分就拒绝启动；只开 http 角色的进程不检查，所以要和 worker 挂同一个卷。

- **清空图片池**：升级后图片的处理规则变了（比如最长边），池里已有的图不会重新处理。要按新规则重来，就停掉所有 madoumaki 进程，删掉图片目录里的全部内容，再启动。图再次出现时会重新下载；在那之前，以前的执行记录里显示「图片已失效」。
- **「过大」标记**：超过下载或解码上限的文件，7 天内不再尝试下载。升级后上限变大了、要立刻重试这些文件，就清空数据库里的 `pool_oversize_marks` 表。
- **从按内容哈希存图的版本升级**：旧的图片表在启动时自动删掉，以前存的图在执行记录里都显示「图片已失效」。旧图片文件不会自动删，也不再用到，文件名是 64 位十六进制，可以手工删：

  ```bash
  find <图片目录> -regextype posix-extended -regex '.*/[0-9a-f]{64}\.png' -delete
  ```

试跑在 http 角色这边执行，所以这边也要能访问 Telegram、t.me 和LLM上游。

### 数据保留

执行记录和动作日志按每个群的保留期限自动删除，用量记录按实例统一的天数删除。删掉的找不回来。

- **默认值**：每群最多留 10000 条、90 天，用量记录留 92 天。Root 在「系统设置」里改默认值（用量记录最少 35 天：额度按自然月算，要读得到本周期的用量记录），在群首页给单个群设例外；群主只能在这之上设得更严。
- **升级提醒**：升级后默认的保留期限立刻生效。worker 启动 10 分钟后的第一轮自动删除，就开始删超出的执行记录、动作日志和 94 天前的用量记录（每群每轮最多 10000 条）。要多留，在这 10 分钟里到「系统设置」把默认值调大或设成不限；运行角色分开部署时，也可以先只升级 http，设好再升级 worker。
- **由 worker 执行**：自动删除每 10 分钟一轮，只在带 worker 角色的进程里跑；只开 http 和 bot 时什么都不会过期。开多个 worker 时同一轮只有一个在删。
- **手动删除**：群主和群管理员可以在记录页勾选删除，或删除当前筛选到的全部执行记录。

`groups.retention_after_left`（环境变量 `MADOUMAKI_GROUPS_RETENTION_AFTER_LEFT`）是离群数据保留期：bot 离群超过这么久，就删掉这个群的蓝图组、蓝图、版本、执行记录、动作日志、临时执行日志、群自带LLM上游、群设置和群管理名单。群的登记、用量记录、Bot加群白名单、Bot准入申请和 Root 给这个群设的例外都保留，bot 回群后照样生效。默认 `0`，不删；要开就不小于 `1h`。期限内 bot 被拉回群就不删。运行角色拆成多个进程时，各进程的这一项要一致。

### 执行记录导出

群主（以及群主允许了的群管理员）可以把执行记录导出成一个下载文件。导出由 worker 角色在 Root 设的时间段里打包，存到配置文件 `[exports]` 指定的存储后端，过了有效期自动删除。`exports.backend` 留空时照常启动，只是不提供导出；已有的导出只要它的后端还配着，照样能下载和清理。

存储后端写在 `[exports.backends.<ID>]` 下，ID 是 1–32 个小写字母、数字或 `-`，`exports.backend` 写其中一个 ID：

- **本地目录**：`type = "local"`，`dir` 是存放目录。运行角色拆成多个进程时，http 和 worker 要挂同一个卷：worker 写文件、删过期文件，http 读文件给人下载。带 worker 角色的进程启动时要求这个目录可写。
- **S3**：`type = "s3"`，`endpoint`、`region`、`bucket` 必填；`public_endpoint` 是下载链接用的地址，留空同 `endpoint`；`prefix` 是对象名前缀；兼容 S3 的自建服务一般要 `path_style = true`。`access_key_id`、`secret_access_key` 建议用环境变量传入。

每个后端的字段都能用环境变量覆盖，变量名是 `MADOUMAKI_EXPORTS_BACKENDS_` 加上 ID（大写、`-` 换成 `_`）和字段名（大写），例如 `MADOUMAKI_EXPORTS_BACKENDS_S3_MAIN_SECRET_ACCESS_KEY`。**环境变量只能覆盖配置文件里已经写了的后端，不能凭空建一个。**`exports.backend` 指的后端不存在、`type` 不认得或缺必填字段时拒绝启动。

- **临时目录**：`exports.temp_dir`（默认 `data/exports-tmp`，环境变量 `MADOUMAKI_EXPORTS_TEMP_DIR`）是打包时用的，只有带 worker 角色的进程用，启动时要求可写。要留够「并发数 × 2 × 单个文件大小上限」，并发数和单个文件大小上限在「系统设置」里，默认 1 和 2 GB，就是 4 GB。
- **用 S3 就是交给第三方存放**：导出文件里有群消息和个人资料，存到 S3 就是交给这个服务存放，建议打开桶的服务端加密。
- **桶的生命周期规则**：建议给桶配一条生命周期规则，清掉没传完的分段上传，以及因故漏删、早已过了有效期的文件。
- **换后端**：改了 `exports.backend` 之后，新的导出存到新后端，旧导出还在旧后端里。旧后端那一段配置要留到上面的文件都过期清完，删早了这些导出既下载不了也清不掉。
- **对时**：有效期、时间段和批次间隔都按各进程的本机时间算，部署在多台机器上时要对好时间（如开 NTP）。
- **只开 http 和 bot**：提交的导出一直排队，等 worker 起来再打包。

**Compose 部署**：`deploy/compose.yaml` 没有挂配置文件，而环境变量建不了后端，所以要用导出就得自己写一份配置文件挂到容器的 `/madoumaki.toml`，并用 `--config` 指过去（镜像的工作目录是 `/home/nonroot`，默认的 `./madoumaki.toml` 读不到 `/madoumaki.toml`）。目录写在 `data` 卷里，例如：

```toml
[exports]
backend = "local-main"
temp_dir = "/data/exports-tmp"

[exports.backends.local-main]
type = "local"
dir = "/data/exports"
```

在 `compose.yaml` 的 `madoumaki` 服务 `volumes` 下加一行 `- ./madoumaki.toml:/madoumaki.toml:ro`，再加 `command: ["--config", "/madoumaki.toml"]`（接在入口的 `serve` 后面）。用 S3 时密钥仍可放在 `.env` 里。

### 蓝图文件

蓝图编辑器的「下载」把一张蓝图存成 `*.madoumaki.json`，蓝图页蓝图组菜单里的「下载蓝图组」把整个蓝图组存成一个文件。文件里只有蓝图名、蓝图简介、执行失败时和当前版本的图（含节点简介和画布位置），不带启用状态、调试模式、版本历史、执行记录和用量。和群绑定的配置下载时清空：决策节点选的LLM上游和模型、私聊管理员选的名单、发送消息里按用户 ID 的 @；决策节点会记下原来LLM上游的协议。

在另一个群的蓝图页点「导入」选文件（最大 10 MB）。蓝图组文件建一个新的蓝图组（重名时加 ` (2)` 之类的后缀），单张蓝图的文件要选放进哪个蓝图组。之后编辑器逐张打开：补上清空的配置（导入时只能选和原来同协议的LLM上游），点「创建并下一张」或跳过。导入的蓝图全部是停用的，建议先试跑再启用。中途离开时已创建的蓝图留着，之后不能接着导入。

### 加密密钥丢失

```bash
madoumaki secrets reset [--config <path>] [--yes]
```

读配置的方式和 `serve` 相同，但只用到 `[database]`。不带 `--yes` 时只打印会清掉多少，什么都不改；带 `--yes` 时清空所有平台密钥、删除所有群自带LLM上游和它们的密钥、清空所有用户 bot 的 token（这些 bot 变成 token 失效，用它们的群停下来），之后可以换一把新的加密密钥启动，再到网页上重填密钥，用户 bot 由登记人重新转发 BotFather 的 token 消息登记。平台LLM上游、LLM上游模板、模型预设、用量记录和用户 bot 本身（登记人、使用权开关）都保留。

**运行前先停掉所有 madoumaki 进程。** 还在运行的进程拿着旧的加密密钥，它之后保存的密钥别的进程解不开，重启时也过不了启动检查。

## 配置

配置项见 [config.example.toml](config.example.toml)，用 `--config <path>` 指定文件，默认 `./madoumaki.toml`；文件不存在时可以全部用环境变量配置。

每一项都能用环境变量覆盖：变量名是 `MADOUMAKI_` 加上段名和键名，用 `_` 连接、全部大写，列表用逗号分隔。例如 `auth.root_ids` 对应 `MADOUMAKI_AUTH_ROOT_IDS=123,456`。bot token 只用 `MADOUMAKI_TELEGRAM_TOKEN` 传入，不要写进配置文件。

额度按 `quota.timezone`（默认 `UTC`）的自然周、自然月算，写 IANA 时区名，如 `Asia/Shanghai`，不能留空，不能写 `Local`。改了它，周期边界跟着变，当前周期的已用量按新边界重新算。

必填项缺失或格式错误、依赖连不上时，进程以退出码 2 退出，并一次性列出所有问题。

## 可信代理

`net.trusted_proxies` 为空时忽略所有转发头。放在反向代理后面时，把代理的地址填进去，例如代理与 madoumaki 在同一台机器上：

```bash
MADOUMAKI_NET_TRUSTED_PROXIES=127.0.0.1/32,::1/128
MADOUMAKI_APP_PUBLIC_URL=https://madoumaki.example.com
```

Caddy：

```caddyfile
madoumaki.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Nginx：

```nginx
server {
    listen 443 ssl;
    server_name madoumaki.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

试跑（`POST /api/groups/{group_id}/blueprints/{blueprint_id}/dry-run`）是同步请求，最长 2 分钟，请求体最大 24 MiB（上传的图按 base64 放在 JSON 里）。代理的超时和请求体上限要放宽到不小于这两个值，否则试跑会被代理切断或返回 413。Caddy 默认不限请求体、不设读写超时，只要没另外加限制就不用改；如果加了，写成：

```caddyfile
madoumaki.example.com {
	request_body {
		max_size 24MiB
	}
	reverse_proxy 127.0.0.1:8080 {
		transport http {
			read_timeout 150s
			write_timeout 150s
		}
	}
}
```

Nginx 默认请求体上限 1 MiB、读超时 60 秒，要在 `location /` 里加：

```nginx
        client_max_body_size 24m;
        proxy_read_timeout 150s;
        proxy_send_timeout 150s;
```
