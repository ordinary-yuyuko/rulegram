local f = redis.call('HMGET', KEYS[1], 'status', 'browser_hash', 'tg_chat_id', 'tg_message_id', 'tg_lang')
if f[1] ~= 'pending' or f[2] ~= ARGV[1] then
  return {'noop', '', '', ''}
end
redis.call('HSET', KEYS[1], 'status', 'cancelled')
return {'cancelled', f[3] or '', f[4] or '', f[5] or ''}
