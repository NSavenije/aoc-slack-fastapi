# aoc/aoc-secrets

Not managed by Argo CD and never committed — create it directly against the
cluster so the values never touch git, CI logs or chat history:

```sh
kubectl -n aoc create secret generic aoc-secrets \
  --from-literal=AOC_LEADERBOARD_ID=... \
  --from-literal=AOC_SESSION=... \
  --from-literal=SLACK_WEBHOOK_URL=... \
  --from-literal=VESTABOARD_API_KEY=...
```

`SLACK_WEBHOOK_URL` and `VESTABOARD_API_KEY` are each optional (the job warns
but still runs if both are missing). `AOC_LEADERBOARD_ID` and `AOC_SESSION`
are required — the job exits 1 without them.

The `forgejo-registry` image-pull secret in the same namespace is likewise
created directly, not via git — see the deploy workflow for how it's rotated.
