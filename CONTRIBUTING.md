# Contributing

Thanks for improving fest!

## Development setup

- Arch Linux (the managers shell out to pacman, systemctl, timedatectl, ...)
- Go 1.26+

```bash
go build ./...          # build everything
go run . diff           # try it against your own machine (read-only)
go test ./...           # run the tests
go test -race ./...     # with the race detector
gofmt -l .              # must print nothing (yay/ is vendored, ignore it)
go vet ./...
golangci-lint run       # config in .golangci.yml, excludes yay/
```

The `example/` module must keep compiling; run `cd example && go build ./...`
after touching the public API.

## Adding a resource manager

1. Define a `ResourceName` constant in `resources.go`
2. Define a global slice for wanted items
3. Create an exported function to add items via `addUnique`
4. Implement the `Manager` interface, plus optional capabilities as needed
   (`ExplicitLister`, `ExplicitMarker`, `DependencyTracker`, `Updater`,
   `GoSaver`, `ImplicitWanter`, `UninstallPreviewer`)
5. Add it to `allManagers()` in `main.go`, or register it from user code with
   `fest.Register(myManager{})`

Any change to the exported API also updates the website's reference page:

```bash
go run ./cmd/gendocs   # regenerates docs/api.html; never edit it by hand
```

Add new exported functions to the group table in `cmd/gendocs/main.go`; the
generator and CI both fail if a declaration is missing from the page.

Write table-driven tests alongside your source, following the existing
`*_test.go` files.

## Commit style

Conventional prefix, short subject, bullet-list body:

```
feat: add sysctl manager
```

## Releasing

Tag `vX.Y.Z` and push; the release workflow publishes a GitHub release with
generated notes. Update `CHANGELOG.md` first.

## License

GPL v3. Contributions are licensed under the project license; the vendored
`yay/` copy is GPL v3 as well and stays in sync with upstream.
