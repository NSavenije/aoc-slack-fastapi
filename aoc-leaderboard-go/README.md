# aoc-leaderboard-go

Go container for our private Advent of Code leaderboard. It posts to **Slack** and to the **Vestaboard**.

| | when (Europe/Amsterdam) | what |
|---|---|---|
| **Slack** – leaderboard | every morning at 08:00 (any day of the event) | the full leaderboard |
| **Slack** – new stars | every 15 minutes, 06:00–22:00 | one message with all stars earned in the previous 15 minutes; **no message if there are none** |
| **Vestaboard** | every 30 minutes, **Mon–Fri 08:00–17:00** | a star earned in the previous 30 minutes is shown instead (newest 5); otherwise the next **leaderboard page** (10 people per page, pages cycle with the clock) |

All of it only happens on the event days, **December 1–12** (`EVENT_FIRST_DAY`/`EVENT_LAST_DAY`), and only if `AOC_YEAR`
is the current year.

Everything is derived from the clock, so the job holds **no state** between runs. The trade-off: "new stars" are the
stars whose timestamp falls in the previous *aligned* 15/30-minute window (e.g. a run at 08:00:20 reports
07:45:00–08:00:00). If a scheduled run is skipped entirely, the stars of that window are never reported; if two runs
land in the same window, they are reported twice. A `CronJob` tick landing a few seconds late does either only rarely.

## How it fits together
```
Kubernetes CronJob (every 15 min, Dec 1-12) ──▶ this container, runs once and exits ──▶ adventofcode.com
                                                                   ├──▶ Slack (incoming webhook)
GitHub Actions (deploy) ──build/push "latest" to the──▶ Forgejo    └──▶ Vestaboard (Cloud API)
                          registry (git.noudsavenije.nl)
Argo CD ──syncs aoc-leaderboard-go/k8s/── Forgejo pull-mirror of this repo
```
The binary is a one-shot CLI, not a server: a Kubernetes `CronJob` starts a fresh pod on schedule, it does whatever is
due *now* (the table above) and exits — no idle pod, no inbound networking, nothing listening between runs. The
`CronJob`/`Namespace` manifests live in [`k8s/`](k8s) and are applied by Argo CD (see [`../argocd/`](../argocd)),
which reads them from a Forgejo pull-mirror of this GitHub repo (refreshes on its own every ~10 minutes).

An earlier version of this ran as an HTTP service on STACKIT Functions, triggered by a GitHub Actions cron. It's kept
for reference in [`../aoc-leaderboard-go-stackit/`](../aoc-leaderboard-go-stackit) — frozen, not deployed anymore.
GitHub's scheduled cron was the original reason for moving: it's a shared, best-effort scheduler and silently drops
or delays ticks under load; a `CronJob` on our own cluster doesn't.

## Configuration (env)
| var | required | |
|---|---|---|
| `AOC_LEADERBOARD_ID` | yes | number at the end of the private leaderboard URL |
| `AOC_SESSION` | yes | AoC session cookie, see below |
| `SLACK_WEBHOOK_URL` | no | Slack incoming webhook; skipped if unset |
| `VESTABOARD_API_KEY` | no | Vestaboard Cloud API token; skipped if unset |
| `VESTABOARD_FORCE`, `VESTABOARD_LEGACY` | no | `true` = also post while the board is muted/in quiet hours; `true` = use the old Read/Write API |
| `AOC_YEAR` | no | event year; default: the current year |
| `EVENT_FIRST_DAY`, `EVENT_LAST_DAY` | no | December days on which the schedule is active (default `1` and `12`) |
| `SLACK_LEADERBOARD_HOUR` | no | morning leaderboard hour (default `8`) |
| `SLACK_STARS_FROM_HOUR`, `SLACK_STARS_TO_HOUR` | no | Slack new-stars hours, `to` exclusive (default `6` and `22`; puzzles unlock at 06:00) |
| `VESTA_FROM_HOUR`, `VESTA_TO_HOUR`, `VESTA_WEEKDAYS_ONLY` | no | Vestaboard hours (default `8`, `17`) and Mon–Fri only (default `true`) |
| `STARS_LOOKBACK` | no | default window for a manual `MODE=stars` run (default `30m`) |
| `ALWAYS_ACTIVE=true` | no | ignore the year and event-day check (opening hours still apply) |
| `TIMEZONE`, `AOC_USER_AGENT` | no | default `Europe/Amsterdam` |
| `MODE`, `TARGET`, `DRY`, `RUN_LOOKBACK` | no | manual one-off override, see "Manual run" below; unset = follow the schedule |

Treat `AOC_SESSION`, `SLACK_WEBHOOK_URL` and `VESTABOARD_API_KEY` as secrets — see [`k8s/SECRETS.md`](k8s/SECRETS.md)
for how they're applied to the cluster (never through git).

## Getting the credentials
**AoC session cookie (`AOC_SESSION`).** Log in at adventofcode.com, open the browser dev tools →
Application (Chrome/Edge) or Storage (Firefox) → Cookies → `https://adventofcode.com` → copy the **value** of `session`
(a ~96 character hex string, without the `session=` prefix). It must belong to a member of the leaderboard (the owner is
safest). It is a login credential: keep it only in the cluster secret. It expires after roughly a month and stops working
if you log out; symptom is `advent of code returned HTTP … (expired session cookie?)` – copy a new one and update the secret.

**Leaderboard id (`AOC_LEADERBOARD_ID`).** `adventofcode.com/<year>/leaderboard/private/view/<ID>`. It is normally the owner's AoC user id, so it stays the same across years (but the board for that year must exist). It isn't sensitive by itself.

**Slack webhook (`SLACK_WEBHOOK_URL`).** Reuse last year's Slack app: https://api.slack.com/apps → the app →
*Incoming Webhooks* (toggle on) → *Add New Webhook to Workspace* → pick the channel → copy the
`https://hooks.slack.com/services/…` URL. Remove last year's webhook once the new one works. Quick test:
`curl -X POST -H 'Content-type: application/json' --data '{"text":"test"}' <url>` should answer `ok`.

**Vestaboard (`VESTABOARD_API_KEY`).** A **Cloud API token** (see the [docs](https://docs.vestaboard.com/docs/read-write-api/endpoints)):
create it on web.vestaboard.com → *API* tab (or mobile app → Settings → Advanced Settings) → *Create New Token*, enable only the **Write**
permission; it is shown once. The app posts to `https://cloud.vestaboard.com/` with the token in `X-Vestaboard-Token` and the board as
`{"characters": [[…]]}`. Notes from the docs: more than one message per 15 seconds may be dropped, and a **muted board or quiet hours** reject
messages with HTTP 423 unless `forced` is sent – set `VESTABOARD_FORCE=true` if the board should update then too.

## Deploy
Build/push is GitHub Actions (`deploy.yml`): on a push to `master` touching the Go source, `go.mod`/`go.sum` or the
`Dockerfile`, it tests, builds `linux/amd64` and pushes `git.noudsavenije.nl/aoc/aoc-leaderboard-go` tagged with the
short commit SHA and `latest`. The `CronJob` always pulls `:latest`, so a push is the whole deploy — nothing else
needs to touch the cluster.

**One-time setup**, already done for this repo:
- Forgejo org `aoc` (private) owns the image and the pull-mirror repo.
- `aoc/aoc-slack-fastapi` on Forgejo is a pull-mirror of this GitHub repo (10 min interval) — Argo CD reads manifests
  from there, never from GitHub directly.
- GitHub secrets `FORGEJO_PACKAGE_USERNAME` / `FORGEJO_PACKAGE_TOKEN`: a Forgejo access token with `write:package` +
  `read:package`, used to push the image.
- `aoc` namespace on the cluster has a `forgejo-registry` image-pull secret (same token, read-only use) and an
  `aoc-secrets` Secret (see [`k8s/SECRETS.md`](k8s/SECRETS.md)) — both created directly with `kubectl`, not via git.
- The Argo CD `Application` (`argocd/aoc-leaderboard-application.yaml`) is applied once with `kubectl apply`, not
  synced by Argo CD itself (it lives outside the path Argo CD watches, to avoid managing itself).

## Manual run
There's no HTTP endpoint anymore. To force a one-off run outside the schedule, clone the `CronJob` into a `Job` with
env overrides:
```sh
kubectl create job --from=cronjob/aoc-leaderboard -n aoc manual-1 \
  --dry-run=client -o yaml \
  | kubectl set env -f - --local MODE=stars TARGET=vesta RUN_LOOKBACK=8760h DRY=1 -o yaml \
  | kubectl apply -f -
kubectl logs -n aoc job/manual-1 -f
kubectl delete job -n aoc manual-1   # CronJob keeps only its own scheduled Jobs tidy, not manual ones
```
`MODE` (`leaderboard`|`stars`), `TARGET` (`slack`|`vesta`), `DRY=1` (fetch, post nothing) and `RUN_LOOKBACK` (needs a
unit, e.g. `8760h`) mirror the old `?mode=`/`?target=`/`?dry=1`/`?lookback=` query parameters.

## Choosing the year / testing on 2025
The year is the `AOC_YEAR` env var (default: current year). To test against last year's board outside December,
edit the `CronJob`'s env (`kubectl edit cronjob/aoc-leaderboard -n aoc`, or add `AOC_YEAR`/`ALWAYS_ACTIVE` to
`k8s/cronjob.yaml` and let Argo CD sync it) and run a manual Job as above (`MODE=leaderboard`, or `MODE=stars` with
`RUN_LOOKBACK=8760h` — otherwise "latest stars" only covers the last 30 minutes and is empty for old data). Revert
before December next year — if you forget, the scheduled run refuses to post (`AOC_YEAR is 2025 but it is 2026 …`)
instead of reposting last year's board.

`AOC_LEADERBOARD_ID` is per year – update it if the board has a different id, and make sure the session cookie
belongs to a member of that board.

## Troubleshooting
| symptom | cause / fix |
|---|---|
| `CronJob` never creates a `Job` | check `kubectl get cronjob -n aoc` for `LAST SCHEDULE`; `concurrencyPolicy: Forbid` skips a tick if the previous `Job` is still running |
| `Job` pod `ImagePullBackOff` | `forgejo-registry` pull secret missing/expired in the `aoc` namespace, or the push to `:latest` hasn't happened yet |
| `Job` pod exits 1 immediately, no AoC call made | missing `AOC_LEADERBOARD_ID`/`AOC_SESSION` — check `aoc-secrets` exists in the `aoc` namespace |
| `advent of code returned HTTP …` | expired/wrong `AOC_SESSION`, or wrong leaderboard id/year |
| run log says `skipped: …` | the reason is in the message: outside December 1–12, wrong `AOC_YEAR`, or nothing scheduled at that time (e.g. Vestaboard is Mon–Fri 08:00–17:00 on the half hour). Use a manual `Job` with `MODE=`/`TARGET=` to test |
| run log says `vesta: … -> HTTP 200 {…}` but the board doesn't change | the API accepted the message, so look at the board side: is the token a **Cloud API token** of *this* board, is the board online? Muted/quiet-hours answers 423 (`VESTABOARD_FORCE=true`) |
| "No new stars" in the test year | `RUN_LOOKBACK` too short; use `RUN_LOOKBACK=8760h` |
| `deploy` workflow never starts | it triggers on `master`; check the path filter or start it manually (*Run workflow*) |
| `docker login` / push denied in `deploy.yml` | `FORGEJO_PACKAGE_TOKEN` wrong/expired, or the token lacks `write:package` |
| Argo CD shows `OutOfSync` forever | check `argocd app get aoc-leaderboard`; it syncs from the Forgejo *mirror*, not GitHub directly — confirm the mirror pulled the latest commit (Forgejo repo → Settings → look at "last synced") |

## Develop
```sh
go test ./...
AOC_LEADERBOARD_ID=… AOC_SESSION=… ALWAYS_ACTIVE=true MODE=stars DRY=1 go run .
```
