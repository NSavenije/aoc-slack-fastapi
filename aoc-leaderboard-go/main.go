package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"time"
	_ "time/tzdata" // timezone data inside minimal images
)

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func mustEnv(k string) string {
	v := os.Getenv(k)
	if v == "" {
		slog.Error("missing required environment variable", "name", k)
		os.Exit(1)
	}
	return v
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return def
}

func newJob() *Job {
	loc, err := time.LoadLocation(env("TIMEZONE", "Europe/Amsterdam"))
	if err != nil {
		slog.Error("bad TIMEZONE", "err", err)
		os.Exit(1)
	}
	year := atoi(env("AOC_YEAR", ""), time.Now().In(loc).Year())
	lookback, err := time.ParseDuration(env("STARS_LOOKBACK", "30m"))
	if err != nil {
		slog.Error("bad STARS_LOOKBACK", "err", err)
		os.Exit(1)
	}
	client := &http.Client{Timeout: 20 * time.Second}
	j := &Job{
		Cfg: Config{
			Year: year, Loc: loc,
			FirstDay:             atoi(env("EVENT_FIRST_DAY", ""), 1),
			LastDay:              atoi(env("EVENT_LAST_DAY", ""), 12),
			SlackLeaderboardHour: atoi(env("SLACK_LEADERBOARD_HOUR", ""), 8),
			SlackStarsFrom:       atoi(env("SLACK_STARS_FROM_HOUR", ""), 6),
			SlackStarsTo:         atoi(env("SLACK_STARS_TO_HOUR", ""), 22),
			VestaFrom:            atoi(env("VESTA_FROM_HOUR", ""), 8),
			VestaTo:              atoi(env("VESTA_TO_HOUR", ""), 17),
			VestaWeekdaysOnly:    env("VESTA_WEEKDAYS_ONLY", "true") != "false",
			StarsLookback:        lookback,
			AlwaysActive:         env("ALWAYS_ACTIVE", "") == "true",
		},
		AoC: &AoCClient{
			HTTP: client, Year: year,
			BoardID:       mustEnv("AOC_LEADERBOARD_ID"),
			SessionCookie: mustEnv("AOC_SESSION"),
			UserAgent:     env("AOC_USER_AGENT", "github.com/nsavenije/aoc-leaderboard-go (private leaderboard notifier)"),
		},
		Now: time.Now,
	}
	if k := os.Getenv("VESTABOARD_API_KEY"); k != "" {
		j.Vesta = &Vestaboard{
			HTTP: client, APIKey: k, URL: os.Getenv("VESTABOARD_URL"),
			Force:  env("VESTABOARD_FORCE", "") == "true",
			Legacy: env("VESTABOARD_LEGACY", "") == "true",
		}
	}
	if u := os.Getenv("SLACK_WEBHOOK_URL"); u != "" {
		j.Slack = &Slack{HTTP: client, WebhookURL: u}
	}
	if j.Vesta == nil && j.Slack == nil {
		slog.Warn("neither VESTABOARD_API_KEY nor SLACK_WEBHOOK_URL set: nothing will be posted")
	}
	return j
}

// main runs a single check and exits. A Kubernetes CronJob invokes it every
// 15 minutes during the event window; the job itself decides from the clock
// what is due (see run.go's autoPlan), so a missed or doubled-up tick is
// harmless.
//
// MODE, TARGET, DRY and RUN_LOOKBACK let a manually created Job override the
// schedule for a one-off run, e.g.:
//
//	kubectl create job --from=cronjob/aoc-leaderboard manual-1 \
//	  -n aoc --dry-run=client -o yaml \
//	  | kubectl set env -f - --local MODE=stars TARGET=vesta RUN_LOOKBACK=8760h -o yaml \
//	  | kubectl apply -f -
func main() {
	job := newJob()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	opts := Options{
		Mode:   Mode(os.Getenv("MODE")),
		Target: Target(os.Getenv("TARGET")),
		Dry:    os.Getenv("DRY") == "1",
	}
	if v := os.Getenv("RUN_LOOKBACK"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			slog.Error("bad RUN_LOOKBACK", "err", err)
			os.Exit(1)
		}
		opts.Lookback = d
	}

	res, err := job.Run(ctx, opts)
	if err != nil {
		slog.Error("run failed", "err", err, "done", res.Actions)
		os.Exit(1)
	}
	if len(res.Actions) == 0 {
		slog.Info("skipped", "reason", res.Reason)
		return
	}
	slog.Info("done", "actions", res.Actions)
}
