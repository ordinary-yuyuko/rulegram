-- 不读 TIME，只靠键的过期时间：换成「有序集合 + 时间戳」的话，miniredis 的 FastForward 不动 TIME，测试会全错。
local p = redis.call('PTTL', KEYS[1])
if p > 0 then
  return {'pause', p}
end
local slot = ''
if #KEYS > 2 then
  for i = 3, #KEYS do
    if redis.call('SET', KEYS[i], ARGV[3], 'NX', 'PX', ARGV[2]) then
      slot = KEYS[i]
      break
    end
  end
  if slot == '' then
    return {'concurrency', 0}
  end
end
local limit = tonumber(ARGV[1])
if limit > 0 then
  -- 满了要退掉刚占的并发位，且先看再加：占着位等下一分钟会把并发白白卡住；先加再判断会让被拒的请求把下一个窗口也占掉。
  local n = tonumber(redis.call('GET', KEYS[2]) or '0')
  if n >= limit then
    if slot ~= '' then
      redis.call('DEL', slot)
    end
    local ttl = redis.call('PTTL', KEYS[2])
    if ttl < 0 then
      redis.call('PEXPIRE', KEYS[2], 60000)
      ttl = 60000
    end
    return {'per_minute', ttl}
  end
  n = redis.call('INCR', KEYS[2])
  if n == 1 or redis.call('PTTL', KEYS[2]) < 0 then
    redis.call('PEXPIRE', KEYS[2], 60000)
  end
end
return {'ok', slot}
