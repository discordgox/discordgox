---
name: discord-verify-and-bench
description: >-
  Use this skill to run full-repository quality gates for `discord.go`: `CGO_ENABLED=0`
  static analysis, race-detector unit tests, JSON v1/v2 compatibility tests, zero-alloc
  hot-path benchmarks, fuzz tests, and OpenAPI v10 specdiff verification.
---

# `discord.go` Verification, Benchmarking & Fuzzing Runbook

Use this skill before completing any phase or when auditing performance, memory allocations, and Discord API v10 compliance.

## 1. Standard Quality Gate

Run the repository verification script:
[verify.sh](./scripts/verify.sh)

Or execute the steps directly:
1. **Pure-Go Static Analysis (`CGO_ENABLED=0`)**:
   ```bash
   CGO_ENABLED=0 go vet ./...
   ```
2. **Race-Detector Test Suite**:
   ```bash
   go test -count=1 -race ./...
   ```

## 2. Hot-Path Allocation & Throughput Benchmarks

Run the benchmark suite with allocation reporting:
```bash
go test -bench=. -benchmem ./...
```

Verify that hot paths maintain zero or minimal heap allocations:
- `snowflake.Parse` / `ID.MarshalJSONTo`: `0 allocs/op`
- `cache.MemoryStore.Get` (32-shard LRU hit): `0 allocs/op`
- `permissions.ComputeChannelPermissions`: `0 allocs/op`
- `voice.AES256GCMRTPCipher.SealRTP` / `OpenRTP` (with preallocated buffer): `0 allocs/op`
- Value-type sub-managers (`guild.Members()`, `guild.Roles()`, `channel.Threads()`): `0 allocs/op`

## 3. JSON v1 & v2 Dual-Engine Compatibility Check

Whenever modifying `types/`, `option/`, `snowflake/`, or `bitfield/`:
```bash
go test -count=1 -race -v ./types -run TestJSONV1
```
Confirm that both `encoding/json` (v1) and `encoding/json/v2` produce identical round-trip semantics for `omitzero`, `Optional[T]`, `Nullable[T]`, `AnyComponent`, `Permissions`, and `snowflake.ID` map keys.

## 4. OpenAPI v10 SpecDiff Check (Once `internal/specdiff` is Present)

Compare implemented `rest/` routes and `types.ErrorCode` constants against Discord's OpenAPI v10 specification:
```bash
go test -count=1 -v ./internal/specdiff/...
```
