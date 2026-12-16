# tadpole

**Find your next job on autopilot.** tadpole is an open-source job crawler your AI agent drives.

Looking for a job is a second job. Job sites repost the same role under new titles and leave it up long after it closed, and every application means typing the same CV into a new form. tadpole does that part for you: it crawls employers' own job boards (Greenhouse, Lever, Ashby, Workday, Workable, SmartRecruiters, Teamtailor, Recruitee and Personio) into a SQLite database on your machine, your agent searches it and fills the forms, and nothing is sent until you approve it. Search from Claude Code, Claude Desktop, Cursor or Codex over MCP, from a local dashboard, or from the command line.

It never crawls LinkedIn, Indeed or other aggregators. It reads only public applicant tracking system APIs, with per-host rate limits and conditional requests.

## Demo

One command connects tadpole to your agent and loads the built-in employer list:

```sh
tadpole init
# ✓ crawled 73 employers
# ✓ registered the tadpole MCP server with Claude Code
```

Then talk to your agent in plain language:

```
You    find London backend roles posted this week that fit my CV, under £120k

Agent  search_jobs(loc: "london", seniority: "senior", since: "7d") → 11 results
       Reading the three closest matches…

       Here are the strongest fits:
       1. Senior Backend Engineer, Ads Platform · Spotify · London · Lever
       2. Platform Engineer · Monzo · London · Greenhouse
       3. Backend Engineer, Payments · Wise · London · Ashby

You    apply to the Spotify one

Agent  prepare_application(job: "spotify-ads-platform")
       Filled 6 fields from your CV. Two need your eyes:
       · "A system you're proud of" → drafted from your CV
       · Salary expectations → £95,000 base (from your profile)
       queue_application(...) → waiting for your approval in the dashboard
```

Nothing goes out until you open the dashboard and press send. The application page keeps the review short: any legal agreement you have to answer yourself sits at the top, the answers your agent drafted come next, and the fields filled straight from your CV are tucked behind a line you can expand if you want them. One button approves and sends it, in a visible Chrome window on your machine.

## What you can ask

| Ask your agent | What it calls |
| --- | --- |
| "Backend roles in London posted this week, over £80k" | `search_jobs` |
| "Read the Monzo posting and tell me if it fits my CV" | `get_job` |
| "Here's my CV, build my application profile" | `set_profile` |
| "Prepare an application for that role" | `prepare_application`, `queue_application` |
| "Track Stripe's careers page too" | `add_company`, `crawl` |
| "Where have I applied, and what happened?" | `list_applications` |
| "I got an interview at Cloudflare" | `mark_status` |

## Getting started

### 1. Install

Needs Go 1.27.

```sh
go install tadpole.work/tadpole/cmd/tadpole@latest
```

### 2. Connect your agent

```sh
tadpole init                          # Claude Code (default)
tadpole init --client claude-desktop  # or cursor, codex
```

`init` creates `~/.tadpole`, loads the built-in employer list and registers `tadpole mcp` with the client, backing up any config file it edits.

To add it by hand instead, point your client at `tadpole mcp`. Use the full path from `which tadpole` if the client doesn't share your shell's `PATH`.

Claude Desktop (`~/Library/Application Support/Claude/claude_desktop_config.json` on macOS) and Cursor (`~/.cursor/mcp.json`):

```json
{
  "mcpServers": {
    "tadpole": { "command": "tadpole", "args": ["mcp"] }
  }
}
```

Codex (`~/.codex/config.toml`):

```toml
[mcp_servers.tadpole]
command = "tadpole"
args = ["mcp"]
```

### 3. Try it

Restart the client and ask: "find London backend roles posted this week that fit my CV". To apply, give the agent your CV first so it can build your profile.

## Tools

| Tool                          | What it does                                                         |
| ----------------------------- | -------------------------------------------------------------------- |
| `search_jobs`                 | Full-text search with location, country, seniority, type, salary and date filters |
| `get_job`                     | One posting with its full description and apply link                 |
| `list_companies`, `add_company` | See the tracked employers, or add one from a careers URL           |
| `crawl`, `crawl_status`       | Crawl in the background and follow progress                          |
| `get_profile`, `set_profile`  | Your application profile, which the agent builds from your CV        |
| `prepare_application`, `queue_application` | Read an employer's form, fill it from your profile, and queue the agent's answers for your approval |
| `get_application`, `list_applications`, `mark_status`, `discard_application` | Track applications and what happened next |

Text that comes from job boards is marked as untrusted in every tool result. `tadpole mcp --http 127.0.0.1:7778` serves the same tools over HTTP on loopback only, with a bearer token kept in `~/.tadpole/mcp-token`.

## Apply, with you in control

tadpole fills Greenhouse, Lever and Ashby forms, the ones that need no account. Your agent answers the custom questions from your CV, then the application waits in the dashboard. The review groups the form by who filled it: legal agreements for you to answer, the answers your agent drafted, and a collapsed list of the fields taken from your CV, so the parts that need your attention are the parts you see first.

- **Nothing is sent without your approval.** Agents cannot approve unless you set `TADPOLE_AGENT_APPROVAL=true`.
- **Legal agreements are yours to answer.** Arbitration, consent and certification questions are never filled by the agent or by tadpole.
- **Sent in a visible Chrome window on your machine.** If a CAPTCHA appears, tadpole waits for you to solve it. It never uses solving services or hides that it is a browser.
- **Guard rails in the database.** A daily cap (`TADPOLE_DAILY_CAP`, default 10, at most 50); no second application to the same job, or to the same role at the same company within 30 days; forms only on the ATS's own hosts; and if the employer changes the form after you approve, it comes back to you.
- **No silent retries.** If tadpole stops mid-submission, the application is marked unknown until you confirm what happened.

Screenshots of each form before and after sending are kept in `~/.tadpole/applications/`. Workday and other systems that need an account are handed back to you with the link.

```sh
tadpole apply prepare <job-id>     # the agent normally does this
tadpole apply approve <app-id>     # or approve in the dashboard
tadpole apply run                  # send approved applications (tadpole ui also does this)
tadpole apply run --dry-run <app-id>  # fill the form in Chrome and stop before sending
```

## The hosted feed

The crawler is free and does everything above on its own. The paid feed, a one-time lifetime license from [tadpole.work](https://tadpole.work), adds:

- a curated employer list crawled around the clock, so your copy is fresh without running `tadpole crawl --watch`
- job history, such as when a role was first seen, and closed jobs
- semantic search, so "SWE" finds "Software Engineer" and "quant dev" finds "trading systems engineer"

```sh
tadpole sync --key tp_live_...   # first sync downloads a snapshot, later ones fetch only changes
tadpole search "backend roles in fintech" --mode hybrid
```

A license works on up to three of your machines, with one sync every 15 minutes per machine. Semantic search sends only your search text to the feed server to turn it into a vector. It is not stored or logged, and your CV never leaves your machine. Without the feed, search falls back to keyword matching.

## Dashboard

```sh
tadpole ui --open
```

A local page for jobs, applications, employers and crawls at `127.0.0.1:7777`. It also sends approved applications unless you pass `--no-send`. It opens only from the link it prints, and refuses requests from other sites.

## Command line

```sh
tadpole crawl                                   # first run adds the built-in employer list, then crawls it
tadpole search rust --loc london                # full-text search, best match first
tadpole search --seniority intern --country GB  # filters only, newest first
tadpole search "data engineer" --since 7d --remote --json
tadpole add https://careers.acme.com            # add an employer from its careers page, board URL or slug
tadpole crawl --company acme                    # crawl one employer now
tadpole crawl --watch                           # keep crawling every 3 hours
tadpole companies                               # what is tracked, and when it was last crawled
tadpole profile set profile.json                # save an application profile (JSON Resume plus extras)
tadpole doctor                                  # check the local setup
```

Run `tadpole <command> -h` for every flag.

Everything lives in `~/.tadpole` (directory `0700`, database `0600`). Several tadpole processes can share it safely: crawls take leases, so no two processes crawl the same employer at once.

## Configure

Every setting is optional. Environment variables override the defaults:

| Variable              | Default      | Meaning                                       |
| --------------------- | ------------ | --------------------------------------------- |
| `TADPOLE_HOME`        | `~/.tadpole` | Database and raw payload location             |
| `CRAWL_CONCURRENCY`   | `16`         | Employers crawled at once                     |
| `CRAWL_HOST_RPS`      | `2`          | Requests per second to any one host           |
| `CRAWL_WORKDAY_RPS`   | `0.5`        | Requests per second across all Workday tenants |
| `CRAWL_INTERVAL`      | `3h`         | Minimum time between crawls of one employer (`serve`) |

`tadpole serve` runs the scheduled crawler with `/healthz`, `/metrics` and an authenticated `POST /admin/crawl`, and needs `CRAWLER_ADMIN_TOKEN` (16+ characters). The Docker image runs it with data in `/data`.

Workday boards are large, so tadpole fetches full descriptions only for Workday postings whose title reads as early careers. Other Workday postings are stored with their title, location and dates.

## Performance

Measured on an Apple Silicon MacBook with `tadpole bench`, which you can rerun yourself.

**Engine, offline.** 200 fake Greenhouse boards with 50 postings each, served locally with p50 120 ms / p99 900 ms latency, 2% 503s and 0.5% 429s:

| Concurrency | First pass | Jobs/s | Second pass (ETag 304s) | Peak heap |
| ----------- | ---------- | ------ | ----------------------- | --------- |
| 1           | 34.3 s     | 283    | 34.9 s                  | 10 MB     |
| 4           | 10.0 s     | 982    | 9.3 s                   | 11 MB     |
| 16          | 2.6 s      | 3,594  | 2.6 s                   | 12 MB     |
| 64          | 1.7 s      | 5,573  | 1.1 s                   | 16 MB     |

**Real boards.** The 73 built-in employers: 21,876 jobs on the first crawl with no errors, in 17 minutes, almost all of it the 14 Workday tenants under their shared rate budget. Recrawling the 59 Greenhouse, Lever and Ashby boards took 23 s, and 58 of them answered 304 Not Modified.

With the real per-host limit of 2 requests per second, the limiter rather than the engine sets the pace, which is the point.

## Troubleshooting

**The agent doesn't list the tadpole tools.** Restart the client after `tadpole init`. If it still can't start the server, replace `"tadpole"` in its config with the full path from `which tadpole`, then run `tadpole doctor`.

**`no profile yet: build one from the user's CV and save it with set_profile first`** Give the agent your CV and ask it to build your profile, or save one with `tadpole profile set profile.json`.

**`unknown location "…"; try a major city, or filter by countries`** Use a major city, or filter by country code instead (`--country GB`).

**`host blocks automated access; pausing it`** in the crawl log. Many Workday boards answer automated requests with a bot challenge. tadpole pauses that host for 12 hours and never tries to get around the challenge; other employers keep crawling.

**`license keys start with tp_live_`** Paste the whole key from your purchase email into `tadpole sync --key`.

**`… (the feed allows one sync every 15 minutes per machine)`** Wait and sync again; between syncs, search uses your local copy.

## Develop

```sh
pnpm install   # once: installs the commit hooks (commitlint, lint-staged)
make lint      # go vet, gofmt, the no-comments check, biome
make test      # go test -race ./...
```

Code has no comments: `make lint` rejects them in Go, SQL, TypeScript and CSS. Commits follow Conventional Commits, one per complete change. See [CONTRIBUTING.md](CONTRIBUTING.md); contributors sign the [CLA](CLA.md).

## License

[AGPL-3.0](LICENSE).
