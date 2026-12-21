# Contributing

Changes to pairing or framing should document compatibility with the previous version. Keep the public relay optional and keep automatic clipboard access opt-in on both devices.

- Go code lives in `main.go` and `channel.go`. Static UI files are in `web/`. Packaging and the macOS menu bar helper are in `packaging/`.
- Run `gofmt -w *.go`, `go vet ./...` and `go test ./...`. On a supported system also run `go test -race ./...`. The default suite uses a loopback relay and synthetic data. Direct tests use local ICE without external STUN. The macOS test uses a dedicated named pasteboard. Native Windows clipboard integration tests run only on disposable GitHub runners.
- For an optional internet smoke test, `RELAY_SMOKE=1 go test -count=1 -run '^TestOnline$' .` connects two local test clients to the default public relay. Only generated data is exchanged. Public CI skips this test.
- Describe the platform and tested behavior in the pull request. For UI changes, use synthetic examples in screenshots. Keep personal data, pairing files and system inventory out of reports.

Contributions are distributed under the [MIT license](LICENSE).

Keep the assistant bridge scoped to the paired exchange folder. Preserve independent local and peer permissions. Use generated fixtures and temporary profiles for testing. Verify both direct and relayed requests, interrupted writes, unpairing and backward compatibility. Never use a personal session, clipboard or model account for automated tests.
