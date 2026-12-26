---
description: 配置文件和 MADOUMAKI_* 环境变量怎么配合，附完整的配置文件样例和 Compose 环境变量样例。
---

# 配置项

Madoumaki 从配置文件和环境变量读配置，环境变量优先。

- 配置文件默认是工作目录下的 `madoumaki.toml`，可以用 `--config` 指定。文件不存在时全部用默认值和环境变量。Compose 部署要用配置文件时，挂到容器的 `/madoumaki.toml`。
- 每一项都能用环境变量设：`MADOUMAKI_<段名>_<键名>`，全部大写。比如 `[app]` 段的 `public_url` 是 `MADOUMAKI_APP_PUBLIC_URL`。列表用逗号分隔。
- 只有一个例外：`[secrets]` 段的 `key` 如果在配置文件里写了，就以文件为准，环境变量不会覆盖它。这是为了防止一个误设的环境变量悄悄换掉加密密钥。
- 执行记录导出的存储后端（`[exports.backends.<ID>]`）只能在配置文件里新建，环境变量只能覆盖已经写了的后端的字段：`MADOUMAKI_EXPORTS_BACKENDS_<ID 大写、- 换成 _>_<字段大写>`。

启动时会一次检查所有配置，有问题的项一起报出来。

## 配置文件样例

下面是仓库根目录的 `config.example.toml`，每项的含义写在注释里。

<<< @/../config.example.toml

## Compose 用的环境变量

下面是 `deploy/.env.example`。

<<< @/../deploy/.env.example{bash}
