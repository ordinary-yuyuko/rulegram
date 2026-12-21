-- 只延长不缩短：换成现成的 SetBackoff 会把已有的更长暂停改短。
if redis.call('PTTL', KEYS[1]) < tonumber(ARGV[1]) then
  redis.call('SET', KEYS[1], '1', 'PX', ARGV[1])
end
return 0
