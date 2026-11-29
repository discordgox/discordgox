package metrics

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestNoopRecorderImplementsInterface(t *testing.T) {
	var r Recorder = NoopRecorder{}
	r.OnRESTRequest("GET", "/gateway", 200, 10*time.Millisecond)
	r.OnRESTRateLimit("/channels/:id/messages", false, 500*time.Millisecond)
	r.OnGatewayEvent(0, "MESSAGE_CREATE", 2*time.Millisecond)
	r.OnGatewayHeartbeat(0, 25*time.Millisecond)
	r.OnGatewayReconnect(0, true)
	r.OnCacheAccess("users", true)
	r.OnCacheEvict("messages", 3)
}

func TestFuncsRecorderCallbacks(t *testing.T) {
	var restCalls, rlCalls, gwEvents, gwHBs, gwReconnects, cacheAccess, cacheEvict atomic.Int64

	var r Recorder = &Funcs{
		RESTRequest: func(method, bucketRoute string, status int, d time.Duration) {
			if method == "POST" && bucketRoute == "/channels/:id/messages" && status == 200 && d > 0 {
				restCalls.Add(1)
			}
		},
		RESTRateLimit: func(bucketRoute string, global bool, retryAfter time.Duration) {
			if bucketRoute == "/channels/:id/messages" && !global && retryAfter == time.Second {
				rlCalls.Add(1)
			}
		},
		GatewayEvent: func(shardID int, eventType string, d time.Duration) {
			if shardID == 1 && eventType == "GUILD_CREATE" && d >= 0 {
				gwEvents.Add(1)
			}
		},
		GatewayHeartbeat: func(shardID int, latency time.Duration) {
			if shardID == 1 && latency == 42*time.Millisecond {
				gwHBs.Add(1)
			}
		},
		GatewayReconnect: func(shardID int, resumable bool) {
			if shardID == 1 && resumable {
				gwReconnects.Add(1)
			}
		},
		CacheAccess: func(entity string, hit bool) {
			if entity == "guilds" && hit {
				cacheAccess.Add(1)
			}
		},
		CacheEvict: func(entity string, count int) {
			if entity == "messages" && count == 5 {
				cacheEvict.Add(1)
			}
		},
	}

	r.OnRESTRequest("POST", "/channels/:id/messages", 200, 5*time.Millisecond)
	r.OnRESTRateLimit("/channels/:id/messages", false, time.Second)
	r.OnGatewayEvent(1, "GUILD_CREATE", time.Millisecond)
	r.OnGatewayHeartbeat(1, 42*time.Millisecond)
	r.OnGatewayReconnect(1, true)
	r.OnCacheAccess("guilds", true)
	r.OnCacheEvict("messages", 5)

	if restCalls.Load() != 1 || rlCalls.Load() != 1 || gwEvents.Load() != 1 ||
		gwHBs.Load() != 1 || gwReconnects.Load() != 1 || cacheAccess.Load() != 1 || cacheEvict.Load() != 1 {
		t.Fatalf("unexpected callback counts: rest=%d rl=%d ev=%d hb=%d rc=%d ca=%d ce=%d",
			restCalls.Load(), rlCalls.Load(), gwEvents.Load(), gwHBs.Load(), gwReconnects.Load(), cacheAccess.Load(), cacheEvict.Load())
	}

	// Partial / nil Funcs should never panic.
	var partial *Funcs
	partial.OnRESTRequest("GET", "/", 200, 0)
	(&Funcs{}).OnCacheEvict("users", 1)
}
