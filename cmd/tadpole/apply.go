package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/oklog/ulid/v2"
	"tadpole.work/tadpole/internal/apply"
	"tadpole.work/tadpole/internal/fetch"
	"tadpole.work/tadpole/internal/store"
)

const defaultDailyCap = 10

type applyKit struct {
	service *apply.Service
	worker  *apply.Worker
}

func newApplyKit(e *env, st *store.Store, home string) applyKit {
	var browser apply.Browser
	if chrome, err := apply.FindChrome(); err == nil {
		browser = apply.RodBrowser{ChromePath: chrome}
	}
	preparer := apply.Preparer{Client: fetch.New(), Browser: browser}
	return applyKit{
		service: &apply.Service{Store: st, Home: home, Preparer: preparer, NewID: newApplicationID},
		worker: &apply.Worker{Store: st, Preparer: preparer, Browser: browser, Home: home,
			DailyCap: dailyCap(e), Log: e.logger(true)},
	}
}

func newApplicationID() string { return "a_" + strings.ToLower(ulid.Make().String()) }

func dailyCap(e *env) int {
	n, err := strconv.Atoi(e.getenv("TADPOLE_DAILY_CAP"))
	if err != nil || n <= 0 {
		return defaultDailyCap
	}
	return min(n, store.HardDailyCap)
}

func agentApproval(e *env) bool {
	on, _ := strconv.ParseBool(e.getenv("TADPOLE_AGENT_APPROVAL"))
	return on
}

func runApply(ctx context.Context, e *env, args []string) error {
	fs := e.flags("apply", "prepare <job-id> | answer <app-id> --answers file.json | show <app-id> | approve <app-id> | run | list | resolve <app-id> | discard <app-id>")
	answersFile := fs.String("answers", "", "answer: JSON object of field key to answer")
	consentFlags := fs.String("consent", "", "approve: comma-separated key=option answers for consent questions")
	yes := fs.Bool("yes", false, "approve: skip the confirmation prompt")
	once := fs.Bool("once", false, "run: submit at most one application, then exit")
	dryRun := fs.String("dry-run", "", "run: fill this application's form in Chrome and stop before submitting")
	submitted := fs.Bool("submitted", false, "resolve: the application did reach the employer")
	notSubmitted := fs.Bool("not-submitted", false, "resolve: the application did not reach the employer")
	stateFilter := fs.String("state", "", "list: comma-separated states")
	positional, err := parseInterleaved(fs, args)
	if err != nil {
		return err
	}
	if len(positional) == 0 {
		fs.Usage()
		return errUsage
	}
	home, err := e.home()
	if err != nil {
		return err
	}
	st, err := e.openStore(ctx)
	if err != nil {
		return err
	}
	defer st.Close()
	kit := newApplyKit(e, st, home)
	arg := func() (string, error) {
		if len(positional) < 2 {
			fs.Usage()
			return "", errUsage
		}
		return positional[1], nil
	}

	switch positional[0] {
	case "prepare":
		jobID, err := arg()
		if err != nil {
			return err
		}
		prepared, err := kit.service.Prepare(ctx, jobID)
		if err != nil {
			return err
		}
		return printJSON(e, prepared)
	case "answer":
		id, err := arg()
		if err != nil {
			return err
		}
		answers := map[string]any{}
		if *answersFile != "" {
			b, err := os.ReadFile(*answersFile)
			if err != nil {
				return err
			}
			if err := json.Unmarshal(b, &answers); err != nil {
				return fmt.Errorf("%s: %w", *answersFile, err)
			}
		}
		app, err := kit.service.Queue(ctx, id, answers)
		if err != nil {
			return err
		}
		fmt.Fprintf(e.stdout, "%s is waiting for approval: tadpole apply approve %s\n", app.ID, app.ID)
		return nil
	case "show":
		id, err := arg()
		if err != nil {
			return err
		}
		return showApplication(ctx, e, st, id)
	case "approve":
		id, err := arg()
		if err != nil {
			return err
		}
		if err := showApplication(ctx, e, st, id); err != nil {
			return err
		}
		consents := map[string]string{}
		for _, pair := range list(*consentFlags) {
			k, v, ok := strings.Cut(pair, "=")
			if !ok {
				return fmt.Errorf("--consent wants key=option, got %q", pair)
			}
			consents[k] = v
		}
		if !*yes && !confirm(e, "Send exactly this to the employer? Type yes to approve: ") {
			return errors.New("not approved")
		}
		if err := kit.service.Approve(ctx, id, consents); err != nil {
			return err
		}
		fmt.Fprintln(e.stdout, "approved; tadpole ui or tadpole apply run sends it in a visible Chrome window")
		return nil
	case "run":
		if kit.worker.Browser == nil {
			return apply.ErrNoChrome
		}
		if *dryRun != "" {
			res, err := kit.worker.DryRun(ctx, *dryRun)
			if err != nil {
				return err
			}
			fmt.Fprintf(e.stdout, "%s: %s (screenshots in %s)\n", res.Outcome, res.Detail, apply.ArtifactsDir(home, *dryRun))
			return nil
		}
		if *once {
			if _, err := st.RecoverInterruptedSubmissions(ctx); err != nil {
				return err
			}
			worked, err := kit.worker.RunOnce(ctx)
			if err == nil && !worked {
				fmt.Fprintln(e.stdout, "no approved applications waiting")
			}
			return err
		}
		fmt.Fprintf(e.stderr, "sending approved applications (daily cap %d); press Ctrl-C to stop\n", kit.worker.DailyCap)
		kit.worker.Loop(ctx, 15*time.Second)
		return nil
	case "list":
		var states []store.AppState
		for _, s := range list(*stateFilter) {
			states = append(states, store.AppState(s))
		}
		apps, err := st.ListApplications(ctx, states, 100)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
		fmt.Fprintln(w, "ID\tSTATE\tCOMPANY\tTITLE\tUPDATED\tOUTCOME")
		for _, a := range apps {
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", a.ID, a.State, truncate(a.Company, 20), truncate(a.Title, 40),
				a.UpdatedAt.Local().Format("2006-01-02 15:04"), a.Outcome)
		}
		return w.Flush()
	case "resolve":
		id, err := arg()
		if err != nil {
			return err
		}
		if *submitted == *notSubmitted {
			return errors.New("pass exactly one of --submitted or --not-submitted")
		}
		return st.ResolveUnknown(ctx, id, *submitted)
	case "discard":
		id, err := arg()
		if err != nil {
			return err
		}
		return st.DiscardApplication(ctx, id)
	default:
		fs.Usage()
		return errUsage
	}
}

func showApplication(ctx context.Context, e *env, st *store.Store, id string) error {
	app, err := st.GetApplication(ctx, id)
	if err != nil {
		return err
	}
	form, err := apply.FormOf(app)
	if err != nil {
		return err
	}
	fmt.Fprintf(e.stdout, "%s · %s at %s · %s\n%s\n\n", app.ID, app.Title, app.Company, app.State, app.ApplyURL)
	w := tabwriter.NewWriter(e.stdout, 0, 2, 2, ' ', 0)
	for _, f := range form.Fields {
		value := "-"
		if v, ok := app.Answers[f.Key]; ok {
			value = fmt.Sprint(v)
		}
		if f.Kind == apply.KindConsent {
			value = "you decide: " + strings.Join(f.Options, " | ")
			if v, ok := app.Consents[f.Key]; ok {
				value = v
			}
		}
		fmt.Fprintf(w, "%s\t%s\t%s\n", f.Kind, truncate(f.Label, 60), truncate(value, 80))
	}
	if app.Detail != "" {
		fmt.Fprintf(w, "\nnote\t%s\n", app.Detail)
	}
	return w.Flush()
}

func confirm(e *env, prompt string) bool {
	fmt.Fprint(e.stderr, prompt)
	line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
	return strings.EqualFold(strings.TrimSpace(line), "yes")
}

func printJSON(e *env, v any) error {
	enc := json.NewEncoder(e.stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
