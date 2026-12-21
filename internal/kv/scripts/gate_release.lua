-- 值相同才删：位过期以后可能已经被别人占了，原来的持有者不能删掉别人的位。
if redis.call('GET', KEYS[1]) == ARGV[1] then
  return redis.call('DEL', KEYS[1])
end
return 0
