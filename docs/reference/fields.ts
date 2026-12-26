// 条件表达式字段、KV 结果字段和限额的说明。字段和限额的列表来自 data.json（由代码生成），这里只补说明；
// 代码里加了新的而这里没写，构建会失败。
export const fieldDesc: Record<string, Record<string, string>> = {
  participant: {
    id: 'Telegram 用户 ID。试跑时手填的人没有真实 ID，读到的是 0。',
    name: '显示的名字。',
    username: '用户名，不带 @；没有用户名时是空字符串。',
    is_bot: '是不是 Bot。',
    is_premium: '是不是 Telegram Premium 用户。',
    is_channel: '是不是以频道身份发言。',
    is_admin: '是不是这个群的群主或群管理员。',
    bio: '个人简介；没有时是空字符串。',
    personal_channel: '挂在个人资料上的个人频道。表达式或文案模板读到它才去查；没挂个人频道时是空，要先和 nil 比较。',
  },
  personal_channel: {
    id: '频道 ID。',
    title: '频道名称。',
    username: '频道用户名，不带 @。',
    subscribers: '订阅人数。',
    description: '频道简介。',
  },
  message: {
    id: '消息 ID。',
    text: '消息正文；没有正文时是图片或文件的说明文字。',
    date: '发送时间，Unix 秒数。',
    link: '这条消息的链接。',
    is_forward: '是不是转发来的。',
    is_edited: '是不是编辑过的消息。',
    has_media: '是否带图片、视频、文件等媒体。',
    links: '正文和按钮里出现的链接。',
    mentions: '正文里出现的 @用户名。',
  },
  member_join: {
    method: '入群方式。',
    invite_link_name: '用的邀请链接的名字；不是通过邀请链接进来的，或链接没有名字时是空字符串。',
  },
  join_request: {
    bio: '申请人在申请里带的简介。',
    invite_link_name: '申请用的邀请链接的名字；没有时是空字符串。',
  },
}

export const kvFieldDesc: Record<string, string> = {
  exists: '键（或哈希字段）在不在。',
  value: '读到的值，或命令的结果。',
  number: '读到的值是十进制数时是这个数，否则为空。',
  bool: '读到的值是 true、false、1 或 0 时是对应的布尔值，否则为空。',
  ok: '这次设置有没有生效；带 NX 或 XX 条件而条件不满足时为 false。',
  full: '群KV库已满、这次写不进去时为 true。',
}

export const decisionFieldDesc: Record<string, string> = {
  answer: '模型给的答案。',
  prob: '模型选这个答案的概率。',
  probs: '每个选项各自的概率。',
  confidence: '模型给出的置信度。',
}

export const limitDesc: Record<string, [string, string]> = {
  nodes: ['一张蓝图最多几个节点', '个'],
  name: ['节点名称、问题 ID、选项名最长', '个字符'],
  description: ['蓝图简介最长', '个字符'],
  node_description: ['节点简介最长', '个字符'],
  ref: ['蓝图引用名最长', '个字符'],
  questions: ['一个决策节点最多几个问题', '个'],
  options: ['一道选择题最多几个选项', '个'],
  instructions: ['问题说明最长', '个字符'],
  label: ['标签最长', '个字符'],
  labels_per_node: ['一个添加标签节点最多几个标签', '个'],
  labels_per_record: ['一条执行记录最多几个标签', '个'],
  expr: ['条件表达式最长', '个字符'],
  template: ['文案模板最长', '个字符'],
  mentions: ['发送消息时最多 @ 几个指定的人', '个'],
  dm_recipients: ['私聊管理员最多发给几个人', '个'],
  delete_after: ['发出的消息最多多久后自动删除', '秒'],
  mute_seconds: ['禁言最长（0 是永久）', '秒'],
  kv_max_wait_min: ['读 KV、写 KV 的「最长等待」最少设', '秒'],
  kv_max_wait_max: ['读 KV、写 KV 的「最长等待」最多设', '秒'],
}
