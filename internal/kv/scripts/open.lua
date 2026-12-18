if redis.call('EXISTS', KEYS[1]) == 0 then
  return {'invalid'}
end
local f = redis.call('HMGET', KEYS[1], 'status', 'locked_tg_id', 'tg_chat_id', 'tg_message_id', 'tg_lang', 'digits', 'decoys', 'ip', 'browser')
if f[1] ~= 'pending' then
  return {'invalid'}
end
local locked = f[2] or ''
if locked == '' then
  redis.call('HSET', KEYS[1], 'locked_tg_id', ARGV[1], 'tg_chat_id', ARGV[2], 'tg_message_id', '0', 'tg_lang', ARGV[3])
  return {'ok_new', f[6], f[7], f[8], f[9], '', '', ''}
end
if locked == ARGV[1] then
  return {'ok_same', f[6], f[7], f[8], f[9], f[3] or '', f[4] or '', f[5] or ''}
end
redis.call('HSET', KEYS[1], 'status', 'cancelled')
return {'conflict', '', '', '', '', f[3] or '', f[4] or '', f[5] or ''}
