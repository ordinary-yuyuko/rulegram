-- 不读 TIME，时间由调用方传入：miniredis 拨时钟不动 TIME。令牌按千分之一存成整数：浮点写进 hash 会变成科学计数法。
local now = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])
local cap = tonumber(ARGV[3]) * 1000
local mode = ARGV[4]
local arg = tonumber(ARGV[5])

local h = redis.call('HMGET', KEYS[1], 'issued', 'served', 'tok', 'last')
local issued = tonumber(h[1]) or 0
local served = tonumber(h[2]) or 0
local tok = tonumber(h[3]) or cap
local last = tonumber(h[4]) or now

if now > last then
  tok = math.min(tok + (now - last) * rate, cap)
  last = now
end
if tok > cap then
  tok = cap
end

local function release()
  local k = math.min(math.floor(tok / 1000), issued - served)
  if k > 0 then
    served = served + k
    tok = tok - k * 1000
  end
end

local function waitFor(n)
  local need = (n - served) * 1000 - tok
  if need <= 0 then
    return 0
  end
  return math.ceil(need / rate)
end

release()

local status, n, wait
if mode == 'take' then
  n = issued + 1
  wait = waitFor(n)
  if wait > arg then
    status, n = 'busy', 0
  else
    issued = n
    release()
    status = 'ok'
    if served >= n then
      wait = 0
    end
  end
else
  n = arg
  if n > issued then
    status, wait = 'lost', 0
  elseif served >= n then
    status, wait = 'ok', 0
  else
    status, wait = 'wait', waitFor(n)
  end
end

redis.call('HSET', KEYS[1], 'issued', issued, 'served', served, 'tok', tok, 'last', last)
redis.call('PEXPIRE', KEYS[1], 600000)
return {status, n, wait}
