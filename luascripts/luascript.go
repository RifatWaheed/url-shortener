package luascripts

const TokenBucketScript = `

local key = KEYS[1]
local capacity = tonumber(ARGV[1])
local rate = tonumber(ARGV[2])

local t   = redis.call('TIME')
local now = tonumber(t[1]) + tonumber(t[2]) / 1000000

-- STEP 1 : look in the cup
-------------------------------------
local data = redis.call('HMGET', key, 'tokens', 'last')
local tokens = tonumber(data[1])
local last = tonumber(data[2])

-- STEP 2 : no cup yet (tokens is nil)? -> full cup, and last = now
-------------------------------------------------------------------
if tokens == nil then
	tokens = capacity
	last = now
end 

-- STEP 3: top up: tokens = smaller of (capacity) and (tokens + seconds passed * rate)
---------------------------------------------------------------------------------------
if capacity < tokens + (now - last) * rate then
	tokens = capacity
else
	tokens = tokens + (now - last) * rate
end


-- STEP 4 : if there's atleast 1 token let them in
--------------------------------------------------------
local allowed = 1
if tokens >= 1 then
	tokens = tokens -1
else
	allowed = 0
end

-- STEP 5 : put the cup back in the locker
--------------------------------------------------------
redis.call('HSET', key, 'tokens', tokens, 'last', now)
redis.call('EXPIRE', key, math.ceil(capacity/rate))

-- STEP 6: return allowed
------------------------------------
return allowed

`
