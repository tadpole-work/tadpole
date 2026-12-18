package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

var version = "dev"

type command struct {
	name    string
	summary string
	run     func(ctx context.Context, env *env, args []string) error
}

var commands = []command{
	{"init", "set up ~/.tadpole and register tadpole with an MCP client", runInit},
	{"crawl", "crawl employer job boards into the local database", runCrawl},
	{"search", "search crawled jobs", runSearch},
	{"add", "find the job board behind a careers URL or slug and track it", runDiscover},
	{"discover", "same as add", runDiscover},
	{"harvest", "list every employer board on a hiring platform as a seed CSV", runHarvest},
	{"sync", "pull the hosted job feed (needs a license key)", runSync},
	{"companies", "list the employers being crawled", runCompanies},
	{"profile", "show, set or validate the application profile", runProfile},
	{"apply", "prepare, approve and send applications", runApply},
	{"ui", "open the local dashboard (jobs, companies, crawls)", runUI},
	{"mcp", "run the MCP server for Claude and other agents (stdio, or --http)", runMCP},
	{"insights", "backtest opening predictions or list salary cells", runInsights},
	{"doctor", "check the local setup", runDoctor},
	{"bench", "measure crawler throughput against a fake ATS or the real seed list", runBench},
	{"serve", "run the scheduled crawler with health, metrics and admin endpoints", runServe},
	{"version", "print the version", runVersion},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	err := dispatch(ctx, newEnv(os.Stdout, os.Stderr, os.Getenv), os.Args[1:])
	stop()
	if errors.Is(err, flag.ErrHelp) {
		os.Exit(0)
	}
	if errors.Is(err, errUsage) {
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "tadpole:", err)
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func dispatch(ctx context.Context, e *env, args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		usage(e.stdout)
		if len(args) == 0 {
			return errUsage
		}
		return nil
	}
	for _, c := range commands {
		if c.name == args[0] {
			return c.run(ctx, e, args[1:])
		}
	}
	fmt.Fprintf(e.stderr, "tadpole: unknown command %q\n\n", args[0])
	usage(e.stderr)
	return errUsage
}

func usage(w io.Writer) {
	fmt.Fprintln(w, "tadpole: an open-source job crawler your AI agent can drive")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Usage: tadpole <command> [flags]")
	fmt.Fprintln(w)
	for _, c := range commands {
		fmt.Fprintf(w, "  %-10s %s\n", c.name, c.summary)
	}
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Run tadpole <command> -h for a command's flags.")
}

func runVersion(_ context.Context, e *env, _ []string) error {
	fmt.Fprintln(e.stdout, "tadpole", version)
	return nil
}

func parseInterleaved(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		if fs.NArg() == 0 {
			return positional, nil
		}
		positional = append(positional, fs.Arg(0))
		args = fs.Args()[1:]
	}
}
