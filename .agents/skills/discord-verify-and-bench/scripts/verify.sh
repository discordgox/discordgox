#!/usr/bin/env bash
set -euo pipefail

echo "==> [1/6] Running pure-Go static analysis (CGO_ENABLED=0 go vet ./...)"
CGO_ENABLED=0 go vet ./...

echo "==> [2/6] Running race-detector test suite (go test -count=1 -race ./...)"
go test -count=1 -race ./...

echo "==> [3/6] Compiling live E2E test tag (CGO_ENABLED=0 go test -tags=e2e -c -o /dev/null .)"
CGO_ENABLED=0 go test -tags=e2e -c -o /dev/null .

echo "==> [4/6] Running fuzz smoke targets (-fuzztime=1s)"
for spec in \
	"./types FuzzAnyComponentUnmarshal" \
	"./types FuzzAPIErrorUnmarshal" \
	"./types FuzzMessageDataUnmarshal" \
	"./router FuzzPatternCompileAndMatch" \
	"./router FuzzVerifySignature" \
	"./gateway FuzzLimitedDecompReader" \
	"./gateway FuzzCompressedStreamBounds" \
	"./voice FuzzParseIPDiscoveryPacket" \
	"./voice FuzzOpenRTP" \
	"./voice FuzzReadULEB128" \
	"./voice FuzzParseServerBinaryFrame" \
	"./rest FuzzParseRoute" \
	"./snowflake FuzzSnowflakeParseAndJSON"; do
	set -- $spec
	echo "  -> fuzz $1 $2"
	go test -fuzz="^${2}$" -fuzztime=1s "$1"
done

echo "==> [5/6] Running hot-path benchmarks (go test -run=^$ -bench=. -benchmem . ./cache/...)"
go test -run=^$ -bench=. -benchmem . ./cache/...

echo "==> [6/6] Running DAG & OpenAPI v10 specdiff verification"
CGO_ENABLED=0 go run ./internal/mcp/cmd/discord-go-mcp --call=go_list_packages
CGO_ENABLED=0 go run ./internal/mcp/cmd/discord-go-mcp --call=discord_specdiff_routes
CGO_ENABLED=0 go run ./internal/mcp/cmd/discord-go-mcp --call=discord_specdiff_gateway_events

echo "==> All discord.go v1.0.0 quality gates passed!"
