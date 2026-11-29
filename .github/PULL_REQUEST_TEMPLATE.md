## Summary

Describe what changed and why.

## Related Issue

Closes #

## Checklist

- [ ] `CGO_ENABLED=0 go vet ./...` passes
- [ ] `go test -count=1 -race ./...` passes
- [ ] New or updated exported symbols have GoDoc comments
- [ ] Package layering (no circular imports, no subpackage importing root `discord`) is preserved
- [ ] JSON v1 and v2 compatibility (`Optional`/`Nullable` with `omitzero`, no raw primitive pointers) is preserved
