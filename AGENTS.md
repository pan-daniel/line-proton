# line-proton

line-proton is a Go CLI that runs the official Windows LINE desktop app on Linux through Proton, either via Faugus Launcher or on its own. It creates a signed `Proton-LINE`, signs the prefix's DLLs, and provisions fonts and emoji so LINE starts and stays logged in.

User-facing behaviour is described in README.md. The development rules live in CONTRIBUTING.md: read it before changing anything, and follow it where this file says less.

## Commands

- `make ci`: runs every required check in the same four jobs CI runs: format, lint, test, vulncheck. Run it before finishing; a PR only goes in when all four are green.
- `make format` checks `gofmt -l .` and fails on any unformatted file.
- `make lint` runs `go vet ./...`, staticcheck, `stylecheck` and `licensecheck check`.
- `make test` runs `go test -race ./...`.
- `make vulncheck` runs govulncheck.
- `make build` makes a snapshot GoReleaser build; CI uses the same GoReleaser version, pinned in the Makefile.

`go.mod` pins the Go toolchain (1.27.5); tools such as staticcheck and govulncheck come from the `tool` block, so `go tool` downloads the pinned versions. Do not install your own.

## Layout and dependency direction

- `cmd/line-proton` is the only composition root; it wires domain values, application use cases and infrastructure adapters together.
- `internal/domain/*` holds the rules and immutable values. Domain packages may import only other domain packages; they never touch I/O or the other layers.
- `internal/application` orchestrates use cases through the ports declared in `internal/application/ports.go`. It imports domain and `internal/shared`, never `internal/infrastructure`.
- `internal/infrastructure/*` implements the ports (filesystem, authenticode, registry, faugus, umu, fontlib, ...). It imports domain, shared and other infrastructure packages, never `internal/application`.
- `internal/shared` holds small generic helpers (`pipeline`, `sequence`) used by both application and infrastructure.
- `internal/tools` holds `stylecheck`, `licensecheck` and their tests, run by `make lint`.

## Conventions the checker enforces

`internal/tools/stylecheck` fails the build on all of these, and they are the easiest thing to get wrong:

- No comments at all, except `//go:` directives. Do not write doc comments.
- No `else`, no `continue`.
- No control flow (`if`, `for`, `range`, `switch`, `select`) nested inside another control flow.
- Every function must return something, except `main`, `init`, and `Test*`, `Benchmark*`, `Fuzz*`, `Example*` functions.
- Declared names must be spelled out: at least three characters and not one of the abbreviations listed in `check.go`; `ctx` and `err` are the exceptions.

Beyond the checker: domain values have unexported fields, validating constructors and methods that return new values; tests use `testing` with hand-written fakes and stay offline; output goes through `log/slog`, never `fmt.Print*`.

## Never

- Never commit `docs/`; it is gitignored and never committed.
- Never edit `THIRD_PARTY_LICENSES` by hand. After adding or upgrading a dependency, run `go run ./internal/tools/licensecheck write` and commit the result; `make lint` fails otherwise.
- Never push changes directly. Changes go through a pull request, with conventional commit messages such as `fix(prefix): keep links into Proton-LINE`; the release changelog is built from them.
- Never add a dependency without a concrete reason; prefer the standard library, and tests use only `testing` and hand-written fakes.
- Never mutate arguments or package state outside infrastructure adapters; pass collaborators in instead of reaching for globals.
