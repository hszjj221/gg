# Contributing

Thanks for helping improve `gg`.

## Development Setup

Requirements:

- Go 1.26 or newer
- Node 24 for the Web, Electron, and documentation builds
- An OpenAI-compatible API key for manual smoke tests

Run the local checks before sending a pull request:

```bash
make check   # gofmt + go vet + go test ./...
go run ./cmd/gg --help
```

Run the Web and Electron checks from `ui/`.

```bash
npm ci
npm run typecheck
npm test
npm run build:web
npm run build:daemon
npm run test:contract
```

Run `npm ci` and `npm run build` from `website/docs/` to check and build the published documentation.

## Pull Requests

Keep pull requests small and focused. Include tests for behavior changes, and update `README.md` when user-facing behavior changes.

For ongoing architecture work, see the [architecture governance ledger](docs/architecture-governance/README.md).

## Documentation

All user-facing documents are bilingual: English is the default (`README.md`, `docs/*.md`), Simplified Chinese lives in the `.zh-CN.md` twin (`README.zh-CN.md`, `docs/<name>.zh-CN.md`). When you add or change a document, update both versions and keep cross-links within the same language.

For code style, use standard Go formatting:

```bash
go fmt ./...
```

## Security

Do not report security vulnerabilities in public issues. See `SECURITY.md` for private reporting guidance.
