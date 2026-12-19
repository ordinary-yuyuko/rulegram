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
  return {'cancelled', ''}
end
return {'ok', ''}
