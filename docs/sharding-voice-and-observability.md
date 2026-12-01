# Sharding, Voice, and Observability

This guide covers multi-shard `gateway.Manager` operation, distributed sharding hooks, Voice Gateway v8 transport, and telemetry via `metrics.Recorder`.

## Multi-Shard Management (`gateway`)

`discord.New` automatically configures a `gateway.Manager` inside `client.Gateway`. Call `/gateway/bot` automatically or specify sharding manually:

```go
client, err := discord.New(
	token,
	discord.WithIntents(bitfield.IntentsNonPrivileged),
	discord.WithShardCount(4),
	discord.WithShardIDs(0, 1), // Optional: run shards 0..1 of 4 in this worker process
	discord.WithMaxConcurrency(1),
	discord.WithIdentifyThrottler(customRedisThrottler),
	discord.WithSessionStore(customRedisSessionStore),
)
```

### Session Resumption and Sequence Caching

`gateway.Shard` caches `SessionInfo` in memory and bumps the dispatch sequence counter in RAM on every Op 0 event, flushing to `SessionStore` on `READY`, `RESUMED`, Op 11 HeartbeatACK, disconnect, and `CloseResumable`. This avoids blocking event dispatch on external storage round-trips while keeping `shard.Sequence()` current.

Use `CloseResumable` during rolling deploys so restarted processes resume sessions with `gateway.CloseCodeResuming` (`4200`) instead of `1000` (which invalidates sessions):

```go
shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
defer cancel()
if err := client.CloseResumable(shutdownCtx); err != nil {
	log.Println("resumable shutdown error:", err)
}
```

### Broker Consumers (`WithReadOnlyCache` + `HandleRawDispatch`)

If one ingress process maintains Gateway connections and fans raw frames out over a broker (NATS, Kafka, Redis Streams) into stateless worker pods sharing a central cache:

```go
worker, _ := discord.New("",
	discord.WithApplicationID(appID),
	discord.WithReadOnlyCache(true), // Do not mutate StateCache from HandleRawDispatch
	discord.WithCacheConfig(redisCacheConfig),
)
worker.OnMessageCreate(handleMsg)
worker.HandleRawDispatch(ctx, shardID, "MESSAGE_CREATE", rawJSONData)
```

## Voice Gateway v8 and DAVE Status (`voice`)

`client.JoinVoice(ctx, guildID, channelID, opts...)` handles Gateway Op 4 signaling, waits for `VOICE_STATE_UPDATE` and `VOICE_SERVER_UPDATE`, validates the remote `wss://` endpoint, connects Voice WebSocket v8, performs UDP IP discovery (verifying response SSRC), negotiates `aead_aes256_gcm_rtpsize`, and exposes `SendOpus`, `SendSilence`, `SetSpeaking`, `Packets()`, and `LeaveVoice`:

```go
vc, err := client.JoinVoice(ctx, guildID, voiceChannelID, discord.JoinVoiceOptions{
	SelfMute: false,
	SelfDeaf: true,
	Timeout:  15 * time.Second,
})
if err != nil {
	return err
}
defer func() { _ = client.LeaveVoice(context.Background(), guildID) }()

_ = vc.SetSpeaking(ctx, voice.SpeakingMicrophone)
_ = vc.SendSilence(ctx, 5)
```

### DAVE E2EE Requirement (Discord 4017 Enforcement)

Discord voice channels enforce E2EE (DAVE, RFC 9420 MLS). Package `voice` implements the Discord binary frame parser (`ParseServerBinaryFrame`, `BuildClientBinaryFrame`), `DAVECoordinator` transition state machine, ULEB128 framing, and `voice.DAVEEngine` interface, **but the core module has no built-in MLS cryptographic engine** (`CGO_ENABLED=0` constraint). Without supplying a concrete `JoinVoiceOptions.DAVEEngine` (such as a future `voice/dave` sub-module), live Discord voice servers close the voice connection with code `4017`.

`voice.DAVEEngine` includes lifecycle and participant/SSRC tracking hooks driven automatically by `voice.Connection`:

- `Close() error` — invoked once when `Connection.Close` shuts down the voice session permanently (`Reset()` remains used between reconnects).
- `AddUser(userID snowflake.ID) error` — invoked on `OpClientsConnect` (and synced on media activation).
- `RemoveUser(userID snowflake.ID)` — invoked on `OpClientDisconnect`.
- `AssignSSRCToCodec(ssrc uint32, codec uint8) error` — invoked on `OpSpeaking` and media activation (`voice.DAVECodecOpus`).

Engines may additionally implement the optional `voice.DAVEBufferEngine` extension interface (`EncryptAudioTo(dst, opus []byte)` and `DecryptAudioTo(dst []byte, userID snowflake.ID, frame []byte)`) so `DAVECoordinator` reuses caller-provided buffers on the 20ms media path with zero heap allocations. Existing `DAVEEngine` implementations migrating from pre-release drafts only need to add `Close`, `AddUser`, `RemoveUser`, and `AssignSSRCToCodec` (and optionally implement `DAVEBufferEngine`).

## Observability (`metrics` and `slog`)

Structured logging uses Go stdlib `*slog.Logger` passed via `WithLogger` (`slog.New(slog.DiscardHandler)` by default).

Metrics are opt-in and zero-dependency via `metrics.Recorder` or `metrics.Funcs`:

```go
var restRequests atomic.Int64

client, err := discord.New(
	token,
	discord.WithMetrics(&metrics.Funcs{
		RESTRequest: func(method, bucketRoute string, status int, d time.Duration) {
			restRequests.Add(1)
		},
		GatewayHeartbeat: func(shardID int, rtt time.Duration) {
			slog.Debug("heartbeat", "shard", shardID, "rtt", rtt)
		},
		CacheEvict: func(entity string, count int) {
			slog.Debug("cache evict", "entity", entity, "count", count)
		},
	}),
)
```

Callback implementations should be non-blocking and concurrency-safe.
