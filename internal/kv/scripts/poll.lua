local f = redis.call('HMGET', KEYS[1], 'status', 'browser_hash', 'confirmed_tg_id', 'confirmed_username', 'confirmed_display_name', 'confirmed_lang', 'ip', 'browser', 'user_agent')
if not f[1] then
  return {'expired'}
end
local a, b = f[2] or '', ARGV[1]
if #a ~= #b or #a == 0 then
  return {'expired'}
end
-- 比较不提前退出，耗时只取决于长度，不泄露匹配到第几位。
local diff = 0
for i = 1, #a do
  if string.byte(a, i) ~= string.byte(b, i) then
    diff = diff + 1
  end
end
if diff ~= 0 then
  return {'expired'}
end
if f[1] == 'pending' or f[1] == 'cancelled' or f[1] == 'not_eligible' then
  return {f[1]}
end
if f[1] ~= 'confirmed' then
  return {'expired'}
end
-- used 不删除，保留到 TTL 到期：重放旧 mdm_login 时得到明确的 expired，而不是与「不存在」混为一谈后被当成可重试。
redis.call('HSET', KEYS[1], 'status', 'used')
return {'confirmed', f[3] or '', f[4] or '', f[5] or '', f[6] or '', f[7] or '', f[8] or '', f[9] or ''}
