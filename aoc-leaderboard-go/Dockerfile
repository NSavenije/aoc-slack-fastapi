# Runs as a one-shot binary in a Kubernetes CronJob: linux/amd64, numeric non-root user.
FROM --platform=linux/amd64 golang:1.24 AS build
WORKDIR /src
COPY go.mod ./
COPY *.go ./
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o /aoc .

FROM --platform=linux/amd64 gcr.io/distroless/static-debian12:nonroot
COPY --from=build /aoc /aoc
USER 65532
ENTRYPOINT ["/aoc"]
