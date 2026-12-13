package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"

	"tadpole.work/tadpole/pkg/config"
	"tadpole.work/tadpole/pkg/store"
	"tadpole.work/tadpole/seeds"
)

type env struct {
	stdout io.Writer
	stderr io.Writer
	getenv config.Getenv
}

func newEnv(stdout, stderr io.Writer, getenv config.Getenv) *env {
	return &env{stdout: stdout, stderr: stderr, getenv: getenv}
}

func (e *env) flags(name, synopsis string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(e.stderr)
	fs.Usage = func() {
		fmt.Fprintf(e.stderr, "Usage: tadpole %s %s\n\n", name, synopsis)
		fs.PrintDefaults()
	}
	return fs
}

func (e *env) home() (string, error) {
	return config.Home(e.getenv)
}

func (e *env) openStore(ctx context.Context) (*store.Store, error) {
	home, err := e.home()
	if err != nil {
		return nil, err
	}
	return store.Open(ctx, config.DBPath(home))
}

func (e *env) logger(verbose bool) *slog.Logger {
	level := slog.LevelWarn
	if verbose {
		level = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(e.stderr, &slog.HandlerOptions{Level: level}))
}

func seedIfEmpty(ctx context.Context, st *store.Store) (int, error) {
	counts, err := st.Counts(ctx)
	if err != nil || counts.Companies > 0 {
		return 0, err
	}
	community, err := seeds.Community()
	if err != nil {
		return 0, err
	}
	return st.AddCompanies(ctx, community)
}

func (e *env) seed(ctx context.Context, st *store.Store) (int, error) {
	added, err := seedIfEmpty(ctx, st)
	if err != nil {
		return 0, err
	}
	home, err := e.home()
	if err != nil {
		return 0, err
	}
	user, err := seeds.LoadUser(home)
	if err != nil {
		return 0, err
	}
	fromUser, err := st.AddCompanies(ctx, user.Seeds)
	if err != nil {
		return 0, err
	}
	if len(user.NotCrawlable) > 0 {
		names := make([]string, 0, len(user.NotCrawlable))
		for _, emp := range user.NotCrawlable {
			names = append(names, fmt.Sprintf("%s (%s)", emp.Name, emp.ATS))
		}
		fmt.Fprintf(e.stderr, "%s lists %d employers on systems tadpole can't crawl yet: %s\n",
			seeds.UserFileName, len(names), strings.Join(names, ", "))
	}
	return added + fromUser, nil
}
