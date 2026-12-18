if redis.call('HGET', KEYS[1], 'status') == 'used' then
  redis.call('HSET', KEYS[1], 'status', 'confirmed')
  return 1
end
return 0
