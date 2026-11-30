# Contributing to discordgox

Thank you for contributing to `github.com/discordgox/discordgox`. All contributors are expected to follow the [Code of Conduct](CODE_OF_CONDUCT.md).

## Before Opening a Pull Request

1. Search existing [issues](https://github.com/discordgox/discordgox/issues) and [discussions](https://github.com/discordgox/discordgox/discussions) to see if someone is already working on the change.
2. For large API changes or new packages, open an issue first to align on the design.
3. Keep each pull request focused on a single bug fix, endpoint, or feature.

## Development Rules

1. **Go version and pure Go**: Target Go 1.27+ and keep the core module (`go.mod`) compiling with `CGO_ENABLED=0` and no additional external dependencies. Optional heavy integrations belong in separate submodules.
2. **Package layering (zero circular imports)**: Subpackages (`types`, `rest`, `gateway`, `cache`, `builders`, `router`, `voice`, `metrics`, etc.) must never import the root `discord` package. See [docs/architecture-and-production.md](docs/architecture-and-production.md) for the 5-layer hierarchy.
3. **JSON v1 and v2 compatibility**: Use `option.Optional[T]` (2-state) or `option.Nullable[T]` (3-state `PATCH`) with `omitzero` struct tags instead of raw primitive pointers (`*string`, `*int`, `*bool`). Custom JSON types must implement both `encoding/json/v2` (`MarshalJSONTo` / `UnmarshalJSONFrom`) and stdlib `encoding/json` (`MarshalJSON` / `UnmarshalJSON`).
4. **REST route normalization**: When adding REST endpoints in `rest/`, always add or reuse a normalized route constructor in `rest/routes.go` so dynamic snowflakes or tokens do not leak rate-limit buckets.
5. **Comments and docs**: Write clear, concrete GoDoc comments on all exported symbols. Avoid filler prose or decorative comment banners.

## Verification

Run these checks locally before pushing:

```bash
gofmt -l .
CGO_ENABLED=0 go vet ./...
go test -count=1 -race ./...
CGO_ENABLED=0 go test -tags=e2e -c -o /dev/null .
```

Verify examples:

```bash
for dir in _examples/*/; do
  CGO_ENABLED=0 go vet "./${dir%/}"
  CGO_ENABLED=0 go build -o /dev/null "./${dir%/}"
done
```
