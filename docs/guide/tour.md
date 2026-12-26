---
description: 不用部署，先看看管理面板长什么样：登录、搭蓝图、看执行记录、群自己的资源和 Root 的设置。
---

# 功能一览

不想先部署，也能在这一页看看 Madoumaki 的管理面板长什么样、能做哪些事。下面按谁会用到分开放：群主或群管理员管自己的群，Root 管整个实例，每个用户还有自己的 Bot 和用户设备。截图来自管理面板的演示数据，里面的群、人和消息都是编的。

想自己点点看，可以打开[在线演示](/demo/){target="_self"}：同一套演示数据，跑在浏览器里，不连 Telegram，改动不会保存。

## 登录

### 用 Telegram 登录

<div class="shot">
  <img class="light-only" alt="登录页：登录验证码、登录链接的二维码和「打开 Telegram」按钮" src="../images/tour/login-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="登录页：登录验证码、登录链接的二维码和「打开 Telegram」按钮" src="../images/tour/login-dark.webp" width="1440" height="900" loading="lazy">
</div>

管理面板没有密码。点「用 Telegram 登录」后，网页给出一个两位数的登录验证码和登录链接（按钮和二维码）。在 Telegram 里打开链接，Bot 会给出三个数字，点和网页上一样的那个就登录好了。只有发起这次登录的浏览器能完成登录。详见[快速上手](./getting-started#_3-登录管理面板)。

## 群主或群管理员：搭蓝图

群里的页面群主都能用。有几项操作，比如改群服务 Bot、管理群自带LLM上游、导出执行记录，群管理员要群主打开对应的开关才能做。

### 我的群

<div class="shot">
  <img class="light-only" alt="我的群：四个群，带群 ID、群管理类型和群服务状态" src="../images/tour/my-groups-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="我的群：四个群，带群 ID、群管理类型和群服务状态" src="../images/tour/my-groups-dark.webp" width="1440" height="900" loading="lazy">
</div>

列出你是群主或群管理员的群，带群管理类型和群服务状态：服务中、未服务，或者主 Bot 已经不在群内。点进去就是这个群的群首页。

### 群首页

<div class="shot">
  <img class="light-only" alt="群首页：基本信息、主 Bot 和本群服务 Bot" src="../images/tour/group-home-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="群首页：基本信息、主 Bot 和本群服务 Bot" src="../images/tour/group-home-dark.webp" width="1440" height="900" loading="lazy">
</div>

一个群的总览：基本信息、主 Bot 和群服务 Bot、群管理名单、群设置和保留期限。群主可以在这里刷新群信息；最近有蓝图失败时，顶上会提示是哪张蓝图、哪一步。

### 蓝图

<div class="shot">
  <img class="light-only" alt="蓝图页：两个蓝图组，每张蓝图带事件种类、启用开关、调试模式、执行失败时和版本" src="../images/tour/blueprints-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="蓝图页：两个蓝图组，每张蓝图带事件种类、启用开关、调试模式、执行失败时和版本" src="../images/tour/blueprints-dark.webp" width="1440" height="900" loading="lazy">
</div>

蓝图分蓝图组放，事件按顺序经过每张启用的蓝图，拖动就能调整顺序。每张蓝图能看到事件种类、是否启用、调试模式、执行失败时怎么办和当前版本，旁边是它的临时执行日志。上面可以新建蓝图、新建蓝图组、导入和清理旧版本。

### 蓝图编辑器

<div class="shot">
  <img class="light-only" alt="蓝图编辑器：左边是节点面板，画布上是一张审入群申请的蓝图" src="../images/tour/editor-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="蓝图编辑器：左边是节点面板，画布上是一张审入群申请的蓝图" src="../images/tour/editor-dark.webp" width="1440" height="900" loading="lazy">
</div>

左边是节点面板，点击或拖到画布上就添加一个节点；执行线管先后顺序，数据线管读哪个蓝图变量。顶上有蓝图设置、临时执行日志、版本历史、下载、试跑和保存。图里这张 join-review 先让决策节点看一眼入群申请，再由条件节点决定直接批准，还是私聊管理员请他们看看。每种节点能做什么见[节点](../reference/nodes)。

### 检查器

<div class="shot-pair">
  <div class="shot">
    <img class="light-only" alt="决策节点的检查器：LLM上游、模型预设、发给LLM上游的材料和两个问题" src="../images/tour/node-decision-light.webp" width="467" height="969" loading="lazy">
    <img class="dark-only" alt="决策节点的检查器：LLM上游、模型预设、发给LLM上游的材料和两个问题" src="../images/tour/node-decision-dark.webp" width="467" height="969" loading="lazy">
  </div>
  <div class="shot">
    <img class="light-only" alt="条件节点的检查器：一行条件表达式 d1.human.prob < 0.8" src="../images/tour/node-condition-light.webp" width="467" height="969" loading="lazy">
    <img class="dark-only" alt="条件节点的检查器：一行条件表达式 d1.human.prob < 0.8" src="../images/tour/node-condition-dark.webp" width="467" height="969" loading="lazy">
  </div>
</div>

点一个节点，右边的检查器里改它的配置。左图是决策节点：选LLM上游和模型预设，勾上要发给LLM上游的材料，再写问题，可以是是 / 否题，也可以是选项题。右图是条件节点：写一行条件表达式，里面写到的蓝图引用名会成为它的数据输入。能写什么见[条件表达式](../reference/expressions)。

<div class="shot">
  <img class="light-only" alt="条件表达式输入框：打出 d1.reason. 后列出 answer、confidence、prob、probs 和它们的类型" src="../images/tour/node-condition-complete-light.webp" width="466" height="151" loading="lazy">
  <img class="dark-only" alt="条件表达式输入框：打出 d1.reason. 后列出 answer、confidence、prob、probs 和它们的类型" src="../images/tour/node-condition-complete-dark.webp" width="466" height="151" loading="lazy">
</div>

写条件表达式时，打出蓝图引用名和一个点，输入框会列出这里能读的字段和它们的类型。比如 d1 是决策节点，reason 是它的一个选项题，打出 d1.reason. 就会列出 answer、confidence、prob 和 probs。

### 试跑

<div class="shot">
  <img class="light-only" alt="试跑窗口：ad-check 只列普通消息的执行记录，从里面挑一条样例" src="../images/tour/dry-run-pick-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="试跑窗口：ad-check 只列普通消息的执行记录，从里面挑一条样例" src="../images/tour/dry-run-pick-dark.webp" width="1440" height="900" loading="lazy">
</div>

<div class="shot">
  <img class="light-only" alt="试跑结果：join-review 的执行步骤，私聊管理员和记录都标着没有真做" src="../images/tour/dry-run-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="试跑结果：join-review 的执行步骤，私聊管理员和记录都标着没有真做" src="../images/tour/dry-run-dark.webp" width="1440" height="900" loading="lazy">
</div>

试跑拿一条执行记录、临时执行日志或者手填的样例，对还没保存的图跑一遍。决策节点会真的调用LLM上游，处理节点不真做，只显示会做什么，结果也不存。跑完画布上标出走过的节点，右边是每一步的输入和输出；处理节点标着「没有真做」，下面写着它本来会做什么，比如会私聊哪几位管理员、发什么话。

### 版本历史

<div class="shot">
  <img class="light-only" alt="版本历史：v3 是当前版本，v2、v1 可以查看或恢复" src="../images/tour/versions-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="版本历史：v3 是当前版本，v2、v1 可以查看或恢复" src="../images/tour/versions-dark.webp" width="1440" height="900" loading="lazy">
</div>

每保存一次留一个蓝图版本，执行记录上也标着当时跑的是哪一版。旧版本可以查看，也可以恢复到那一版。

### 下载和导入

<div class="shot">
  <img class="light-only" alt="导入蓝图：导入刚下载的 join-review，名字改成 join-review (2)，可以创建或跳过这张" src="../images/tour/import-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="导入蓝图：导入刚下载的 join-review，名字改成 join-review (2)，可以创建或跳过这张" src="../images/tour/import-dark.webp" width="1440" height="900" loading="lazy">
</div>

单张蓝图或整个蓝图组都能下载成文件，拿到别的群导入。图里是把 join-review 下载下来，再在蓝图页导入的样子：本群已经有同名的蓝图，所以名字先改成了 join-review (2)。和群绑定的配置（选的LLM上游、私聊的名单这些）下载时会清掉。导入时一张一张过目，可以改名、跳过；导入的蓝图建出来是停用的，先试跑再到蓝图页启用。

## 群主或群管理员：看效果

### 执行记录

<div class="shot">
  <img class="light-only" alt="执行记录列表：按蓝图、事件种类、标签和时间筛选" src="../images/tour/records-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="执行记录列表：按蓝图、事件种类、标签和时间筛选" src="../images/tour/records-dark.webp" width="1440" height="900" loading="lazy">
</div>

执行过记录节点的执行都留在这里，带当时的执行链和节点图。可以按蓝图、事件种类、标签和时间筛选，也可以导出或删除。

### 执行记录详情

<div class="shot">
  <img class="light-only" alt="执行记录 #1003：事件快照、材料增强、节点图、每一步的结果和取过的资料" src="../images/tour/record-detail-light.webp" width="1440" height="1880" loading="lazy">
  <img class="dark-only" alt="执行记录 #1003：事件快照、材料增强、节点图、每一步的结果和取过的资料" src="../images/tour/record-detail-dark.webp" width="1440" height="1880" loading="lazy">
</div>

一条执行记录里能看到当时的事件快照、材料增强开了哪几项、取过哪些资料；节点图上标着执行顺序，右边是每一步：决策节点每个问题的答案和概率，条件节点读到的值、走了「是」还是「否」，私聊管理员发出的文字和每个收件人。判错了就能找到是哪一步出的问题。

### 动作日志

<div class="shot">
  <img class="light-only" alt="动作日志：删除消息、禁言、踢出、封禁，每条带来源、执行的 Bot、对象和结果" src="../images/tour/action-logs-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="动作日志：删除消息、禁言、踢出、封禁，每条带来源、执行的 Bot、对象和结果" src="../images/tour/action-logs-dark.webp" width="1440" height="900" loading="lazy">
</div>

Bot 对 Telegram 做的每一次动作和结果：删除消息、禁言、踢出、封禁……每条带来源的蓝图和节点、执行的 Bot 和对象。不管蓝图有没有接记录节点，都会留动作日志。

### 群KV库

<div class="shot">
  <img class="light-only" alt="群KV库：按键名前缀分组，带类型、占几项和剩余时间" src="../images/tour/kv-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="群KV库：按键名前缀分组，带类型、占几项和剩余时间" src="../images/tour/kv-dark.webp" width="1440" height="900" loading="lazy">
</div>

本群所有蓝图共用的键值数据，读 KV、写 KV 节点读写的就是这里。可以按键名的开头查，看每个键的类型、占几项和剩余时间，也能手动新建键、删除或清空。用法见[群KV库命令](../reference/kv)。

## 群主或群管理员：群自己的资源

### 群LLM上游页

<div class="shot">
  <img class="light-only" alt="群LLM上游页：上面是平台LLM上游，下面是两个群自带LLM上游" src="../images/tour/group-llm-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="群LLM上游页：上面是平台LLM上游，下面是两个群自带LLM上游" src="../images/tour/group-llm-dark.webp" width="1440" height="900" loading="lazy">
</div>

上面是本群能用的平台LLM上游，花的是平台额度；下面是群自带LLM上游（BYOK）：基于 Root 建的LLM上游模板，填上本群自己的密钥，花的是本群自己的额度。可以测试连接、覆盖密钥，每个群自带LLM上游单独开关允许图片。

### 用量

<div class="shot">
  <img class="light-only" alt="群用量：按天列出每个LLM上游的请求数、成功数、失败率和 token" src="../images/tour/group-usage-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="群用量：按天列出每个LLM上游的请求数、成功数、失败率和 token" src="../images/tour/group-usage-dark.webp" width="1440" height="900" loading="lazy">
</div>

按天列出本群在每个LLM上游上的请求数、成功数、失败率和 token 用量，试跑用掉的单独标出来。

### 群服务 Bot

<div class="shot">
  <img class="light-only" alt="选择群服务 Bot：本实例 Bot、一个可用的用户 Bot，和两个不能用的" src="../images/tour/service-bot-light.webp" width="1188" height="445" loading="lazy">
  <img class="dark-only" alt="选择群服务 Bot：本实例 Bot、一个可用的用户 Bot，和两个不能用的" src="../images/tour/service-bot-dark.webp" width="1188" height="445" loading="lazy">
</div>

选由哪个 Bot 替本群执行蓝图：本实例 Bot，或者有人登记的用户 Bot。主 Bot 负责登记群、刷新群信息和网页登录，不一定是执行蓝图的那个。不能选的会写明原因，比如登记人未允许、token 失效。

### 群设置

<div class="shot">
  <img class="light-only" alt="群设置：自动删除服务消息的开关、频道身份的禁言改为封禁、允许群管理员导出执行记录" src="../images/tour/group-settings-light.webp" width="1188" height="315" loading="lazy">
  <img class="dark-only" alt="群设置：自动删除服务消息的开关、频道身份的禁言改为封禁、允许群管理员导出执行记录" src="../images/tour/group-settings-dark.webp" width="1188" height="315" loading="lazy">
</div>

自动删除服务消息：打开后，Bot 收到入群提示、置顶提示这类服务消息就直接删掉，不经过蓝图。另外还有「频道身份的禁言改为封禁」和「允许群管理员导出执行记录」两个开关。

## Root

这一部分只有 Root 能看到。

### 全部群

<div class="shot">
  <img class="light-only" alt="全部群：每个群的在群状态、群服务 Bot、数量上限、群KV库已用和拉入者" src="../images/tour/root-groups-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="全部群：每个群的在群状态、群服务 Bot、数量上限、群KV库已用和拉入者" src="../images/tour/root-groups-dark.webp" width="1440" height="900" loading="lazy">
</div>

Bot 进过的所有群，可以按主 Bot 在群状态和群服务状态筛选，看每个群的蓝图和群自带LLM上游用了多少、群KV库用了多少，给单个群调整上限。

### 准入设置

<div class="shot">
  <img class="light-only" alt="准入设置：实例准入模式、Bot加群白名单和准入待批准列表" src="../images/tour/root-access-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="准入设置：实例准入模式、Bot加群白名单和准入待批准列表" src="../images/tour/root-access-dark.webp" width="1440" height="900" loading="lazy">
</div>

切换实例准入模式：开放模式下任何群都能把主 Bot 拉进群；白名单模式下只有Bot加群白名单里的群能用，Root 可以先填好群 ID。白名单模式下 Bot 被拉进别的群，会先退出，再记一条 Bot准入申请进准入待批准列表，Root 批准或拒绝；批准后要重新把 Bot 拉进群。

### 按群设材料增强

<div class="shot">
  <img class="light-only" alt="群首页里只有 Root 看得到的「材料增强与图片存储」：每一项跟随默认值、允许或不允许" src="../images/tour/group-grants-light.webp" width="1188" height="719" loading="lazy">
  <img class="dark-only" alt="群首页里只有 Root 看得到的「材料增强与图片存储」：每一项跟随默认值、允许或不允许" src="../images/tour/group-grants-dark.webp" width="1188" height="719" loading="lazy">
</div>

Root 打开一个群的群首页，会多看到几块：材料增强与图片存储、查询预算、能不能用本实例 Bot、平台LLM上游额度、保留期限的例外和群KV库的上限。每一项可以跟随默认值，也可以给这个群单独设。

### 平台LLM上游

<div class="shot">
  <img class="light-only" alt="Root 的 LLM上游页：平台LLM上游、LLM上游模板和群 BYOK 上游设置" src="../images/tour/root-llm-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="Root 的 LLM上游页：平台LLM上游、LLM上游模板和群 BYOK 上游设置" src="../images/tour/root-llm-dark.webp" width="1440" height="900" loading="lazy">
</div>

建平台LLM上游：填好 base URL、平台密钥和模型预设，所有群直接用。建LLM上游模板：只有名称、协议和 base URL，群在模板上填自己的密钥。下面的群 BYOK 上游设置管每个群最多建几个群自带LLM上游、允许群自填 base URL，以及 BYOK 代理。

### 用量

<div class="shot">
  <img class="light-only" alt="全实例用量：按群和LLM上游筛选" src="../images/tour/root-usage-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="全实例用量：按群和LLM上游筛选" src="../images/tour/root-usage-dark.webp" width="1440" height="900" loading="lazy">
</div>

各个群在各个LLM上游上发了多少请求、用了多少 token，可以按群和LLM上游筛选。

### 用户 Bot

<div class="shot">
  <img class="light-only" alt="用户 Bot：两个登记的 Bot，带登记人、服务的群和状态" src="../images/tour/root-bots-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="用户 Bot：两个登记的 Bot，带登记人、服务的群和状态" src="../images/tour/root-bots-dark.webp" width="1440" height="900" loading="lazy">
</div>

所有人登记到本实例的用户 Bot，能看到登记人、服务的群、状态和最后收到更新的时间。可以停用单个 Bot，也可以按登记人禁止、调数量上限。

### 系统设置

<div class="shot">
  <img class="light-only" alt="系统设置：蓝图默认限制、材料增强与图片存储" src="../images/tour/root-settings-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="系统设置：蓝图默认限制、材料增强与图片存储" src="../images/tour/root-settings-dark.webp" width="1440" height="900" loading="lazy">
</div>

整个实例的默认值和维护操作：蓝图默认限制、材料增强与图片存储、保留期限、执行记录导出、群KV库、用户 Bot、清理所有群的旧版本和资料缓存。部署时的配置项见[配置项](../deploy/config)。

## 每个用户都有的

### 我的 Bot

<div class="shot">
  <img class="light-only" alt="我的 Bot：添加 Bot 的三步，和两个已登记的 Bot" src="../images/tour/my-bots-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="我的 Bot：添加 Bot 的三步，和两个已登记的 Bot" src="../images/tour/my-bots-dark.webp" width="1440" height="900" loading="lazy">
</div>

把你在 BotFather 建的 Bot 登记到这里：打开主 Bot 的私聊，把 BotFather 发给你的 token 消息转发过去就行。登记好的 Bot，群主或群管理员可以选为群服务 Bot，替群执行蓝图。

### 用户设备

<div class="shot">
  <img class="light-only" alt="用户设备：三台已登录的浏览器，当前用户设备排在第一" src="../images/tour/devices-light.webp" width="1440" height="900" loading="lazy">
  <img class="dark-only" alt="用户设备：三台已登录的浏览器，当前用户设备排在第一" src="../images/tour/devices-dark.webp" width="1440" height="900" loading="lazy">
</div>

看自己在哪些浏览器上登录着，退出不再用的用户设备，或者一次全部退出。30 天没用过的会话会自动过期。
