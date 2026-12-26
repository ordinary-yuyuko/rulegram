---
layout: home

hero:
  name: Madoumaki
  text: 面向 Telegram 群的低代码 bot 框架
  tagline: 欢迎新人、审入群申请、删广告，在网页上用蓝图拼出来，不用写代码。
  image:
    light: /images/blueprint-light.webp
    dark: /images/blueprint-dark.webp
    alt: Madoumaki 的蓝图编辑器
  actions:
    - theme: brand
      text: 快速上手
      link: /guide/getting-started
    - theme: alt
      text: 功能一览
      link: /guide/tour
    - theme: alt
      text: 在线演示
      link: /demo/
      target: _self
    - theme: alt
      text: 让 AI 来
      link: '#tldr'
    - theme: alt
      text: 部署
      link: /deploy/
    - theme: alt
      text: GitHub
      link: https://github.com/madousho-ai/madoumaki

features:
  - title: 蓝图
    details: 消息源、决策、条件、动作、KV 读写等节点，用连线拼出群里每种事件的处理流程。
    link: /reference/nodes
  - title: 用 LLM 判断
    details: 决策节点把消息和材料增强查到的资料交给你选的LLM上游，按答案分支。
  - title: 群KV库
    details: 每个群一个键值库，蓝图能记住发生过什么，/warn 这类命令也能拼出来。
    link: /reference/kv
  - title: 先试跑，再启用
    details: 对没保存的蓝图试跑；上线后每次执行都能在执行记录里一步步回看。
---
