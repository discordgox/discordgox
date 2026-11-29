// Package metrics defines zero-dependency observability interfaces for discord.go.
// Applications can implement Recorder (or use Funcs) to export REST, Gateway, and Cache
// telemetry to Prometheus, OpenTelemetry, statsd, or structured metrics pipelines.
package metrics

import "time"

// Recorder receives synchronous telemetry callbacks from REST, Gateway, and Cache layers.
// Implementations must be safe for concurrent use by multiple goroutines and should not block.
type Recorder interface {
	OnRESTRequest(method, bucketRoute string, status int, duration time.Duration)
	OnRESTRateLimit(bucketRoute string, global bool, retryAfter time.Duration)
	OnGatewayEvent(shardID int, eventType string, duration time.Duration)
	OnGatewayHeartbeat(shardID int, latency time.Duration)
	OnGatewayReconnect(shardID int, resumable bool)
	OnCacheAccess(entity string, hit bool)
	OnCacheEvict(entity string, count int)
}

// NoopRecorder implements Recorder by discarding all telemetry events.
type NoopRecorder struct{}

// OnRESTRequest implements Recorder.
func (NoopRecorder) OnRESTRequest(string, string, int, time.Duration) {}

// OnRESTRateLimit implements Recorder.
func (NoopRecorder) OnRESTRateLimit(string, bool, time.Duration) {}

// OnGatewayEvent implements Recorder.
func (NoopRecorder) OnGatewayEvent(int, string, time.Duration) {}

// OnGatewayHeartbeat implements Recorder.
func (NoopRecorder) OnGatewayHeartbeat(int, time.Duration) {}

// OnGatewayReconnect implements Recorder.
func (NoopRecorder) OnGatewayReconnect(int, bool) {}

// OnCacheAccess implements Recorder.
func (NoopRecorder) OnCacheAccess(string, bool) {}

// OnCacheEvict implements Recorder.
func (NoopRecorder) OnCacheEvict(string, int) {}

// Funcs implements Recorder by invoking each non-nil callback field.
type Funcs struct {
	RESTRequest      func(method, bucketRoute string, status int, duration time.Duration)
	RESTRateLimit    func(bucketRoute string, global bool, retryAfter time.Duration)
	GatewayEvent     func(shardID int, eventType string, duration time.Duration)
	GatewayHeartbeat func(shardID int, latency time.Duration)
	GatewayReconnect func(shardID int, resumable bool)
	CacheAccess      func(entity string, hit bool)
	CacheEvict       func(entity string, count int)
}

// OnRESTRequest invokes RESTRequest when f and RESTRequest are non-nil.
func (f *Funcs) OnRESTRequest(method, bucketRoute string, status int, duration time.Duration) {
	if f != nil && f.RESTRequest != nil {
		f.RESTRequest(method, bucketRoute, status, duration)
	}
}

// OnRESTRateLimit invokes RESTRateLimit when f and RESTRateLimit are non-nil.
func (f *Funcs) OnRESTRateLimit(bucketRoute string, global bool, retryAfter time.Duration) {
	if f != nil && f.RESTRateLimit != nil {
		f.RESTRateLimit(bucketRoute, global, retryAfter)
	}
}

// OnGatewayEvent invokes GatewayEvent when f and GatewayEvent are non-nil.
func (f *Funcs) OnGatewayEvent(shardID int, eventType string, duration time.Duration) {
	if f != nil && f.GatewayEvent != nil {
		f.GatewayEvent(shardID, eventType, duration)
	}
}

// OnGatewayHeartbeat invokes GatewayHeartbeat when f and GatewayHeartbeat are non-nil.
func (f *Funcs) OnGatewayHeartbeat(shardID int, latency time.Duration) {
	if f != nil && f.GatewayHeartbeat != nil {
		f.GatewayHeartbeat(shardID, latency)
	}
}

// OnGatewayReconnect invokes GatewayReconnect when f and GatewayReconnect are non-nil.
func (f *Funcs) OnGatewayReconnect(shardID int, resumable bool) {
	if f != nil && f.GatewayReconnect != nil {
		f.GatewayReconnect(shardID, resumable)
	}
}

// OnCacheAccess invokes CacheAccess when f and CacheAccess are non-nil.
func (f *Funcs) OnCacheAccess(entity string, hit bool) {
	if f != nil && f.CacheAccess != nil {
		f.CacheAccess(entity, hit)
	}
}

// OnCacheEvict invokes CacheEvict when f and CacheEvict are non-nil.
func (f *Funcs) OnCacheEvict(entity string, count int) {
	if f != nil && f.CacheEvict != nil {
		f.CacheEvict(entity, count)
	}
}
