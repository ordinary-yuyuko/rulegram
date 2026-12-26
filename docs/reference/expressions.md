---
description: 条件表达式和文案模板里能读的变量、字段、函数，以及可能为空、取值固定、时间等规则。
---

# 条件表达式

条件表达式写在条件节点里，算出 `true` 走「是」，算出 `false` 走「否」。发送消息、私聊管理员的文案，以及读 KV、写 KV 的键，也能用 `{{ 表达式 }}` 插入同样的表达式。

表达式的语法来自 [Expr](https://expr-lang.org/docs/language-definition)。下面列的名字、字段和函数都从 Madoumaki 的代码生成，和当前版本一致。

## 能读到什么

表达式里能出现三类名字：

- `src`：消息源。它带哪些变量取决于这张蓝图听的事件，见[消息源的变量](#消息源的变量)。
- `run`：这次执行本身。`run.at` 是执行开始的时间，Unix 秒数。
- 其他节点的蓝图引用名：决策节点的答案（如 `d1.ad.answer`）和读 KV、写 KV 的结果（如 `kvdb1.value`）。条件节点里写到的引用名会自动成为它的数据输入。

```
hasPrefix(src.message.text, "/warn") and src.sender.is_admin and src.reply_sender != nil
```

### 消息源的变量

<!--ref:events-->

### 各类型的字段

<!--ref:types-->

### 决策节点的答案

决策节点的结果按问题 ID 分开读，`d1.<问题 ID>.<字段>`。有哪些字段取决于问题类型和LLM上游的协议：

<!--ref:decision-->

### 群KV库的结果

读 KV、写 KV 节点的结果字段随命令不同，见[群KV库命令](./kv)。

## 可能为空的值

标着「可能为空」的变量和字段（比如普通消息里的 `src.reply_sender`，没回复别人时就是空），读它的字段之前要先和 `nil` 比较，否则表达式通不过检查：

```
src.reply_sender != nil and src.reply_sender.is_admin
```

不能写 `?.`。在文案模板里，读到空的地方输出空白；想给空一个替代的字，用三元运算，`??` 不管用：

```
{{ src.reply_sender != nil ? src.reply_sender.name : "某人" }}
```

## 取值固定的字段

有些字段只会是几个固定的值之一，比如成员入群的 `src.member_join.method`，或决策节点的 `answer`。拿它和字符串比较时，只能写它可能取到的值，写错会直接报错，不会悄悄永远为 false。

## 时间

表达式里没有 `now()`、`date()`、`duration()` 这些时间函数。要用时间，读 `run.at`（这次执行开始的时间）或 `src.message.date`（消息发送的时间），两者都是 Unix 秒数：

```
run.at - src.message.date > 60
```

## 函数

可以用的内置函数共 <!--ref:function-count--> 个，用法见 [Expr 的函数文档](https://expr-lang.org/docs/language-definition)：

<!--ref:functions-->

函数名和 Expr 的关键字不能拿来当蓝图引用名。

## 长度与复杂度

一个条件表达式最多 <!--ref:expr-max-len--> 个字符，语法树最多 <!--ref:expr-max-nodes--> 个节点；超过时编辑器会提示「太长」或「太复杂」。
