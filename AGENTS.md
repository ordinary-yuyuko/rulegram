# AGENTS.md

## 交流

使用 docs/glossary.md 作为词汇表

## 注释

- 默认不写注释。只有两种情况可以写：
  - 坑：不写就会被人"顺手修好"而改坏的地方，例如绕过某个库的 bug、Telegram API 的隐藏限制、必须保持的执行顺序。
  - 少见但重要的设计：读代码能看出"做了什么"，却看不出"为什么必须这样"的地方。
- 注释只写"为什么"，不复述代码在做什么。不写变更记录式注释（如"新增"、"修复了 xx"），这些写在提交信息里。
- 不删除与本次改动无关的已有注释。改动让某条已有注释过时，就同时改掉它。

## 数据只有一份

- 同一份数据只能有一个源头，其他地方都从它机械生成或派生，不手抄副本。例如前端 mock 和测试里的节点种类、端口、事件、限额、群权限动作，从 `make gen` 生成的 `web/src/mock/static.gen.json` 读取；文档参考页从 `docs/reference/data.json` 读取。
- 改了接口或界面，在同一个提交里更新 mock 数据（`web/src/mock/fixtures.ts`、`handlers.ts`）。在线演示和文档截图都来自 mock。`web/src/mock/handlers.test.ts` 列出还在返回生成假数据的接口，新接口会让这份清单变化。

## 供应链

- 不引入 GitHub star 少于 1000 的依赖，Go 和前端都适用。star 按依赖所属的项目算：monorepo 里的包，以及一个项目在自己的组织下拆出来发布的模块，按这个项目的主仓库算。例如 d3 的 `d3-*` 按 `d3/d3` 算，`golang.org/x/*` 按 Go 算，`gorm.io/driver/postgres` 按 GORM 算。例外只有两个：
  - SQLite 驱动，它按可靠性单独评估过。
  - CodeMirror 6（`@codemirror/*`，主仓库 `codemirror/dev`）带进的同一作者的小仓库：`@lezer/*`、`style-mod`、`crelt`、`w3c-keyname`、`@marijn/find-cluster-break`。用户在 2026-12-19 为条件表达式输入框批准。

  要再开例外，先停下来问用户。
- 依赖锁定精确版本：前端 `package.json` 不用 `^`、`~` 或范围版本；`go.sum` 和 `pnpm-lock.yaml` 一并提交。
- CI 里不得改动锁文件：前端用 `pnpm install --frozen-lockfile`。
- 前端只用 pnpm，不用 npm 或 yarn。关闭依赖的安装脚本，最小发布时长设为 2 天，不要为了装某个包放宽这两项。
- CI 运行 `govulncheck` 和 `pnpm audit`，不要为了让 CI 通过而跳过或忽略它们的报告。
- Compose 和 Dockerfile 里的镜像按 digest 固定（`image@sha256:...`），不用 `latest`，也不能只写 tag。

