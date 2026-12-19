if redis.call('EXISTS', KEYS[1]) == 0 then
  return {'invalid', ''}
end
local f = redis.call('HMGET', KEYS[1], 'status', 'locked_tg_id', 'digits')
if f[2] ~= ARGV[1] then
  return {'not_owner', ''}
end
if f[1] ~= 'pending' then
  return {'invalid', f[1]}
end
if ARGV[2] ~= f[3] then
  redis.call('HSET', KEYS[1], 'status', 'cancelled')
  return {'cancelled', ''}
end
if ARGV[6] == 'not_eligible' then
  redis.call('HSET', KEYS[1], 'status', 'not_eligible')
  return {'not_eligible', ''}
end
redis.call('HSET', KEYS[1], 'status', 'confirmed', 'confirmed_tg_id', ARGV[1], 'confirmed_username', ARGV[3], 'confirmed_display_name', ARGV[4], 'confirmed_lang', ARGV[5])
return {'confirmed', ''}
