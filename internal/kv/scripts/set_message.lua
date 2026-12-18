if redis.call('EXISTS', KEYS[1]) == 0 then
  return 0
end
redis.call('HSET', KEYS[1], 'tg_chat_id', ARGV[1], 'tg_message_id', ARGV[2], 'tg_lang', ARGV[3])
return 1
