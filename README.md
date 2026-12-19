# rulegram

自托管的 Telegram 反广告 bot，单个 Go 二进制加 Vue 3 管理面板。

## 本地开发

需要 Go、Node.js（带 corepack）、pnpm，以及带 compose 的 Docker 或 Podman。

```bash
make dev          # 第一次运行时从 config.example.toml 生成 dev.toml 后退出，填写 auth.root_ids
export RULEGRAM_TELEGRAM_TOKEN=<bot token>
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
docker compose -f deploy/compose.yaml ps   # rulegram 应显示 healthy
```

默认使用 SQLite，数据存放在 `data` 卷的 `/data/rulegram.db`。改用 PostgreSQL：在 `.env` 中设置 `POSTGRES_PASSWORD`、`RULEGRAM_DATABASE_DRIVER=postgres` 和 `RULEGRAM_DATABASE_DSN`，然后加上 `--profile pg` 启动。

`RULEGRAM_SECRETS_KEY` 必填（或写在配置文件 `[secrets]` 的 `key` 下，配置文件里有值时以它为准、忽略环境变量），用 `openssl rand -base64 32` 生成，不论开了哪些运行角色都要设。它是加密密钥，用来加密保存在数据库里的平台密钥和群自带密钥，不支持更换，请另行备份。

### 加密密钥丢失

```bash
rulegram secrets reset [--config <path>] [--yes]
```

读配置的方式和 `serve` 相同，但只用到 `[database]`。不带 `--yes` 时只打印会清掉多少，什么都不改；带 `--yes` 时清空所有平台密钥、删除所有群自带LLM上游和它们的密钥，之后可以换一把新的加密密钥启动，再到网页上重填密钥。平台LLM上游、LLM上游模板、模型预设和用量记录都保留。

**运行前先停掉所有 rulegram 进程。** 还在运行的进程拿着旧的加密密钥，它之后保存的密钥别的进程解不开，重启时也过不了启动检查。

## 配置

配置项见 [config.example.toml](config.example.toml)，用 `--config <path>` 指定文件，默认 `./rulegram.toml`；文件不存在时可以全部用环境变量配置。

每一项都能用环境变量覆盖：变量名是 `RULEGRAM_` 加上段名和键名，用 `_` 连接、全部大写，列表用逗号分隔。例如 `auth.root_ids` 对应 `RULEGRAM_AUTH_ROOT_IDS=123,456`。bot token 只用 `RULEGRAM_TELEGRAM_TOKEN` 传入，不要写进配置文件。

必填项缺失或格式错误、依赖连不上时，进程以退出码 2 退出，并一次性列出所有问题。

## 可信代理

`net.trusted_proxies` 为空时忽略所有转发头。放在反向代理后面时，把代理的地址填进去，例如代理与 rulegram 在同一台机器上：

```bash
RULEGRAM_NET_TRUSTED_PROXIES=127.0.0.1/32,::1/128
RULEGRAM_APP_PUBLIC_URL=https://rulegram.example.com
```

Caddy：

```caddyfile
rulegram.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Nginx：

```nginx
server {
    listen 443 ssl;
    server_name rulegram.example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```
