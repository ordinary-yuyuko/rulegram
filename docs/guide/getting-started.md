---
description: 从建 Bot、部署实例、登录管理面板，到给第一个群搭一张蓝图。
---

# 快速上手

这一页带你从零走到「群里有一张蓝图在工作」。部署的细节见[用 Docker Compose 部署](../deploy/)。

## 1. 准备一个 Bot

在 Telegram 里找 [@BotFather](https://t.me/BotFather)，用 `/newbot` 建一个 Bot，记下它给的 token。这个 Bot 是实例的主 Bot，管理面板的登录也走它。

## 2. 部署实例

```bash
git clone https://github.com/madousho-ai/madoumaki.git
cd madoumaki/deploy
cp .env.example .env
```

编辑 `deploy/.env`，至少填好：

- `MADOUMAKI_APP_PUBLIC_URL`：管理面板对外的地址。
- `MADOUMAKI_TELEGRAM_TOKEN`：上一步拿到的 token。
- `MADOUMAKI_AUTH_ROOT_IDS`：你自己的 Telegram 用户 ID。列在这里的人是 Root，能改所有系统设置。
- `MADOUMAKI_SECRETS_KEY`：用 `openssl rand -base64 32` 生成。之后不能更换，务必备份。

然后启动：

```bash
docker compose up -d --build
```

## 3. 登录管理面板

打开 `MADOUMAKI_APP_PUBLIC_URL`，点「用 Telegram 登录」。网页会给出登录链接和二维码，在 Telegram 里打开后，在 Bot 给出的三个数字里点和网页上一样的那个，就登录好了。管理面板没有密码。

## 4. 把 Bot 拉进群

把主 Bot 拉进你要管的群，并设为群管理员。Bot 默认开着隐私模式，不是群管理员就收不到普通消息；也可以去 BotFather 关掉隐私模式后重新拉进群。

实例默认是开放模式，任何群都能拉主 Bot。想只让指定的群用，Root 可以在「准入设置」里切到白名单模式。

## 5. 搭第一张蓝图

在管理面板进入这个群，新建一张蓝图，选它听的事件（普通消息、成员入群或入群申请）。从消息源出发，连上条件节点、发送消息之类的节点，保存并启用。

不确定对不对时，先在编辑器里试跑：拿一条执行记录或手写一个样例跑一遍，决策节点会真的去问模型，处理节点只告诉你它会做什么，不会真动手。

每种节点能做什么见[节点](../reference/nodes)，条件节点里能写什么见[条件表达式](../reference/expressions)。
