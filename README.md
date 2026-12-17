<div align="center">

<img src=".github/banner.png" alt="tadpole: find your next job on autopilot" width="100%">

<br>

Your AI assistant finds jobs on employers' own career pages and fills in your applications.<br>
You approve every one before it goes out.

<br>

[![Website](https://img.shields.io/badge/website-tadpole.work-1b7fcf?style=for-the-badge)](https://tadpole.work)
[![Works with](https://img.shields.io/badge/works%20with-Claude%20%7C%20Cursor%20%7C%20Codex-16181d?style=for-the-badge)](#get-started)
[![License](https://img.shields.io/github/license/tadpole-work/tadpole?style=for-the-badge&color=646870)](LICENSE)
[![Stars](https://img.shields.io/github/stars/tadpole-work/tadpole?style=for-the-badge&color=3ba6f1)](https://github.com/tadpole-work/tadpole/stargazers)

[![CI](https://img.shields.io/github/actions/workflow/status/tadpole-work/tadpole/ci.yml?branch=main&style=flat-square&label=CI)](https://github.com/tadpole-work/tadpole/actions/workflows/ci.yml)
[![Go](https://img.shields.io/github/go-mod/go-version/tadpole-work/tadpole?style=flat-square)](go.mod)
![Runs on your computer](https://img.shields.io/badge/runs%20on-your%20computer-3ba6f1?style=flat-square)
![Free and open source](https://img.shields.io/badge/free-open%20source-3ba6f1?style=flat-square)

**[Get started](#get-started)** · [What you can ask](#what-you-can-ask) · [You stay in control](#you-stay-in-control) · [Paid feed](#the-paid-feed) · [For developers](#for-developers)

</div>

## What is tadpole?

Job hunting is a second job. Job sites repost old roles under new titles and leave them up long after they close. Then you type the same CV into form after form.

tadpole takes that part off your hands. It collects openings straight from employers' own career pages, so you see real, current jobs. You tell your AI assistant what you want in plain English. It finds the matches, checks them against your CV and fills in the applications. You read each one and press send.

tadpole skips LinkedIn, Indeed and other job sites. Your jobs, CV and applications stay on your computer.

## See it in action

```
You        Find London backend roles posted this week that fit my CV, under £120k

Assistant  I found 11. The three closest fits:
           1. Senior Backend Engineer, Ads Platform · Spotify
           2. Platform Engineer · Monzo
           3. Backend Engineer, Payments · Wise

You        Apply to the Spotify one

Assistant  I filled 6 fields from your CV and drafted an answer to
           "A system you're proud of". It's waiting for your approval.
```

You open the dashboard and see the parts that need you first: any legal question you must answer yourself, then the answers your assistant wrote. The fields copied from your CV sit folded underneath. One button sends it.

## Get started

You need [Go](https://go.dev/dl/) 1.27 or newer.

**1. Install tadpole**

```sh
go install tadpole.work/tadpole/cmd/tadpole@latest
```

**2. Connect your assistant**

```sh
tadpole init
```

This sets tadpole up for Claude Code and loads a starter list of employers. For another assistant, add `--client claude-desktop`, `--client cursor` or `--client codex`.

**3. Ask for jobs**

Restart your assistant and ask: "find London backend roles posted this week that fit my CV". Before you apply, give it your CV so it can build your profile.

## What you can ask

| Ask your assistant | What happens |
| --- | --- |
| "Backend roles in London posted this week, over £80k" | Searches every tracked employer |
| "Read the Monzo posting and tell me if it fits my CV" | Opens the full job description |
| "Here's my CV, build my application profile" | Saves the details it fills forms with |
| "Prepare an application for that role" | Fills the form and waits for your approval |
| "Track Stripe's careers page too" | Adds the employer and fetches its jobs |
| "Where have I applied, and what happened?" | Lists your applications |
| "I got an interview at Cloudflare" | Updates that application |

## You stay in control

- **You approve every application.** Your assistant can prepare one but can't send it.
- **You answer legal questions.** Neither tadpole nor your assistant touches arbitration, consent or certification questions.
- **You can watch it send.** tadpole fills the form in a Chrome window on your screen. If a CAPTCHA appears, it waits for you to solve it.
- **Limits stop mistakes.** tadpole sends 10 applications a day at most, never applies to the same job twice, and won't reapply to the same role at a company within 30 days.
- **Changes come back to you.** If an employer edits the form after you approve, you review it again.
- **Problems don't get retried.** If sending stops halfway, tadpole asks you what happened.

tadpole keeps a screenshot of each form before and after sending. It applies on Greenhouse, Lever and Ashby. For employers that make you create an account, such as those on Workday, it hands you the link.

## Dashboard

```sh
tadpole ui --open
```

Opens a page on your computer with your jobs, applications and employers. You approve and send applications from here.

## The paid feed

The free app does everything above. A license from [tadpole.work](https://tadpole.work) adds:

- a large list of employers checked 24/7, so your jobs stay fresh without tadpole running
- job history, such as when a role first appeared and which jobs have closed
- smarter search, so "SWE" finds "Software Engineer"

```sh
tadpole sync --key tp_live_...
```

One license covers three of your computers. Smarter search sends your search words to our server and nothing else. We don't store them, and your CV stays on your computer.

## Common problems

**My assistant doesn't show the tadpole tools.** Restart it after `tadpole init`. Still missing? Run `tadpole doctor`.

**It says I have no profile yet.** Give your assistant your CV and ask it to build your profile.

**It doesn't know my city.** Try a larger city nearby, or search by country instead.

**It says license keys start with `tp_live_`.** Paste the whole key from your purchase email.

**It says to wait before syncing.** The feed allows one sync every 15 minutes. Search keeps working on your saved jobs in the meantime.

## For developers

tadpole crawls employers' public applicant tracking system APIs (Greenhouse, Lever, Ashby, Workday, Workable, SmartRecruiters, Teamtailor, Recruitee, Personio, iCIMS, SAP SuccessFactors, Oracle Recruiting, Eightfold, Oleeo, Phenom and Avature) and the Apple and Amazon jobs sites into a SQLite database in `~/.tadpole`, and serves it to agents over MCP. It uses per-host rate limits and conditional requests, and never crawls aggregators.

<details>
<summary><b>MCP tools</b></summary>

| Tool | What it does |
| --- | --- |
| `search_jobs` | Full-text search with location, country, seniority, type, salary and date filters |
| `get_job` | One posting with its full description and apply link |
| `list_companies`, `add_company` | See the tracked employers, or add one from a careers URL |
| `crawl`, `crawl_status` | Crawl in the background and follow progress |
| `get_profile`, `set_profile` | Your application profile, which the agent builds from your CV |
| `prepare_application`, `queue_application` | Read an employer's form, fill it from your profile, and queue the agent's answers for your approval |
| `get_application`, `list_applications`, `mark_status`, `discard_application` | Track applications and what happened next |

Every tool result marks text from job boards as untrusted. `tadpole mcp --http 127.0.0.1:7778` serves the same tools over HTTP on loopback only, with a bearer token kept in `~/.tadpole/mcp-token`.

</details>

<details>
<summary><b>Manual client setup</b></summary>

`tadpole init` creates `~/.tadpole`, loads the built-in employer list and registers `tadpole mcp` with the client, backing up any config file it edits. To add it by hand, point your client at `tadpole mcp`. Use the full path from `which tadpole` if the client doesn't share your shell's `PATH`.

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

</details>

<details>
<summary><b>Command line</b></summary>

```sh
tadpole crawl                                   # first run adds the built-in employer list, then crawls it
tadpole search rust --loc london                # full-text search, best match first
tadpole search --seniority intern --country GB  # filters only, newest first
tadpole search "data engineer" --since 7d --remote --json
tadpole search "backend roles in fintech" --mode hybrid  # semantic search, needs the paid feed
tadpole add https://careers.acme.com            # add an employer from its careers page, board URL or slug
tadpole crawl --company acme                    # crawl one employer now
tadpole crawl --watch                           # keep crawling every 3 hours
tadpole companies                               # what is tracked, and when it was last crawled
tadpole profile set profile.json                # save an application profile (JSON Resume plus extras)
tadpole apply prepare <job-id>                  # the agent normally does this
tadpole apply approve <app-id>                  # or approve in the dashboard
tadpole apply run                               # send approved applications (tadpole ui also does this)
tadpole apply run --dry-run <app-id>            # fill the form in Chrome and stop before sending
tadpole doctor                                  # check the local setup
```

Run `tadpole <command> -h` for every flag.

Everything lives in `~/.tadpole` (directory `0700`, database `0600`). Several tadpole processes can share it: crawls take leases, so no two processes crawl the same employer at once.

Agents cannot approve applications unless you set `TADPOLE_AGENT_APPROVAL=true`. The guard rails live in the database: a daily cap (`TADPOLE_DAILY_CAP`, default 10, at most 50), no duplicate applications, and forms only on the ATS's own hosts. Screenshots go to `~/.tadpole/applications/`.

The dashboard serves `127.0.0.1:7777`, opens only from the link it prints, refuses cross-site requests, and sends approved applications unless you pass `--no-send`.

A feed license works on up to three machines, with one sync every 15 minutes per machine. The first sync downloads a snapshot, later ones fetch only changes. Without the feed, search falls back to keyword matching.

</details>

<details>
<summary><b>Configure</b></summary>

Every setting is optional. Environment variables override the defaults:

| Variable | Default | Meaning |
| --- | --- | --- |
| `TADPOLE_HOME` | `~/.tadpole` | Database and raw payload location |
| `CRAWL_CONCURRENCY` | `16` | Employers crawled at once |
| `CRAWL_HOST_RPS` | `2` | Requests per second to any one host |
| `CRAWL_WORKDAY_RPS` | `0.5` | Requests per second across all Workday tenants |
| `CRAWL_INTERVAL` | `3h` | Minimum time between crawls of one employer (`serve`) |
| `TADPOLE_CHROME_URL` | off | DevTools address of a headless Chrome, like `ws://chrome:9222`, used for careers pages that build their job list with JavaScript |

`tadpole serve` runs the scheduled crawler with `/healthz`, `/metrics` and an authenticated `POST /admin/crawl`, and needs `CRAWLER_ADMIN_TOKEN` (16+ characters). The Docker image runs it with data in `/data`.

Workday boards are large, so tadpole fetches full descriptions only for Workday postings whose title reads as early careers. Other Workday postings keep their title, location and dates. Apple and Amazon list tens of thousands of roles, so tadpole reads their student and internship listings plus the newest 500 roles on each crawl.

Some careers pages build their job list with JavaScript, so a plain fetch finds no jobs. Set `TADPOLE_CHROME_URL` to a headless Chrome you run yourself (for example `docker run -d -p 9222:9222 chromedp/headless-shell`) and tadpole loads such a page there, only when the plain fetch found nothing. It still obeys robots.txt and the per-host rate limit, loads only public addresses, skips images, fonts and stylesheets, and gives each page 25 seconds and 150 requests. tadpole never downloads or starts Chrome itself.

If the crawl log shows `host blocks automated access; pausing it`, that Workday board answered with a bot challenge. tadpole pauses the host for 12 hours and never tries to get around the challenge; other employers keep crawling.

</details>

<details>
<summary><b>Performance</b></summary>

Measured on an Apple Silicon MacBook with `tadpole bench`, which you can rerun yourself.

**Engine, offline.** 200 fake Greenhouse boards with 50 postings each, served locally with p50 120 ms / p99 900 ms latency, 2% 503s and 0.5% 429s:

| Concurrency | First pass | Jobs/s | Second pass (ETag 304s) | Peak heap |
| ----------- | ---------- | ------ | ----------------------- | --------- |
| 1           | 34.3 s     | 283    | 34.9 s                  | 10 MB     |
| 4           | 10.0 s     | 982    | 9.3 s                   | 11 MB     |
| 16          | 2.6 s      | 3,594  | 2.6 s                   | 12 MB     |
| 64          | 1.7 s      | 5,573  | 1.1 s                   | 16 MB     |

**Real boards.** The 73 built-in employers: 21,876 jobs on the first crawl with no errors, in 17 minutes, almost all of it the 14 Workday tenants under their shared rate budget. Recrawling the 59 Greenhouse, Lever and Ashby boards took 23 s, and 58 of them answered 304 Not Modified.

With the real per-host limit of 2 requests per second, the rate limiter sets the pace, not the engine.

</details>

<details>
<summary><b>Classifier and places</b></summary>

**Classifier.** `pkg/careers/testdata/labelled.jsonl` holds real-style postings with their right answers. `go test ./pkg/careers -run Labelled -v` prints how many the classifier gets right for each field. To handle a new edge case, add a line for it first, then change the code until it passes. A line with a `known` note logs a known miss without failing the build.

**Places.** `pkg/normalize/cities.tsv.gz` maps every city of 15,000 or more people to its country. `make cities` rebuilds it from GeoNames.

</details>

<details>
<summary><b>Develop</b></summary>

```sh
pnpm install   # once: installs the commit hooks (commitlint, lint-staged)
make lint      # go vet, gofmt, the no-comments check, biome
make test      # go test -race ./...
```

Code has no comments: `make lint` rejects them in Go, SQL, TypeScript and CSS. Commits follow Conventional Commits, one per complete change. See [CONTRIBUTING.md](CONTRIBUTING.md); contributors sign the [CLA](CLA.md).

</details>

## Credits

City data is from [GeoNames](https://www.geonames.org/), licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).

## License

[AGPL-3.0](LICENSE).
