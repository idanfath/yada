# yada

A Go CLI to connect to Android devices and control them from a Linux PC. See README.md for what it does.

- No code comments. Reasons go in README.md, open work goes in TODO.md. Lines that tools read, such as `//go:embed`, are fine.
- Before a commit: `gofmt -l .`, `go vet ./...`, `go test -race ./...`.
- Tests on real devices: `YADA_TEST_DEVICES=tab,fold go test -count=1 -run OnDevices ./internal/control`. It types Shift and volume keys on them.
- `./install.sh` builds and installs for the current user.
