# Contributing to tadpole

Thanks for helping. Bug reports, new employers and new applicant tracking system adapters are the most useful contributions.

## Before you start

- Open an issue for anything larger than a small fix, so we can agree on the approach first.
- Sign the [Contributor License Agreement](CLA.md). The CLA check comments on your first pull request; reply with the sentence it gives you. You only sign once.

## Setup

You need Go (the version in `go.mod`), and Node 24 with pnpm for the commit hooks.

```sh
pnpm install          # commit hooks and commitlint
make lint             # go vet, gofmt, golangci-lint and the no-comments check
make test             # go test -race ./...
```

## Rules

- Branch from `main` and open a pull request. Nobody pushes to `main` directly.
- Commit messages follow [Conventional Commits](https://www.conventionalcommits.org) with a scope from `commitlint.config.mjs`, for example `feat(crawl): add the SmartRecruiters adapter`.
- Write code that explains itself: `make lint` rejects comments in Go and SQL. Use clear names and small functions.
- Add or update tests for what you change. Fixtures for job boards go in `testdata/`.
- Keep the crawler polite: public ATS APIs only, per-host rate limits and conditional requests. Never add aggregators such as LinkedIn, Indeed, Bright Network or Gradcracker.
- Don't weaken the application guard rails: human approval before anything is sent, daily caps, no duplicate applications, and legal or equal-opportunities questions left for the person to answer.
- Never commit secrets. gitleaks scans every pull request.

## Adding employers

Add a row to `seeds/companies.csv` with the employer's ATS and board. To track employers only for yourself, list them in `~/.tadpole/seeds.yaml` instead; see `seeds/seeds.example.yaml`.

## Layout

- `cmd/tadpole`: the CLI.
- `pkg/`: packages other modules can import: crawler and scheduler (`crawl`), ATS adapters (`source`), the job model (`normalize`), storage and search (`store`), early-careers tags (`careers`), ranking (`rank`), notifications (`notify`), the crawler HTTP server (`server`) and the hosted-feed client and protocol (`feed`).
- `internal/`: CLI-only code: MCP server, dashboard and form filling.
