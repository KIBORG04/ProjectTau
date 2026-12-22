FROM golang:1.25-alpine AS builder
WORKDIR /usr/src/taustats

ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
RUN go build -v -o /out/ ./cmd/ProjectTau ./cmd/online_stats ./cmd/ProjectTauBot

FROM alpine:3.21 AS map_tiles_generator
RUN apk add --no-cache ca-certificates git python3 py3-pillow \
    && wget -qO /usr/local/bin/dmm-tools https://github.com/SpaceManiac/SpacemanDMM/releases/download/suite-1.12/dmm-tools \
    && chmod 0755 /usr/local/bin/dmm-tools

WORKDIR /usr/src/taustats
COPY scripts/generate_map_tiles.py ./scripts/generate_map_tiles.py
RUN mkdir -p /usr/src/taustats/data/map_tiles

ENTRYPOINT ["nice", "-n", "19", "python3", "/usr/src/taustats/scripts/generate_map_tiles.py", "--dmm-tools", "/usr/local/bin/dmm-tools", "--out-dir", "/usr/src/taustats/data/map_tiles", "--jobs", "1", "--skip-if-ready", "--cleanup-work-dir"]

FROM alpine:3.21 AS app
RUN apk add --no-cache ca-certificates tzdata

WORKDIR /usr/src/taustats

COPY --from=builder /out/ /usr/local/bin/
COPY web/templates ./web/templates
COPY web/static ./web/static

RUN mkdir -p /usr/src/taustats/web/static/data /usr/src/taustats/data/map_tiles /usr/src/taustats/config

ENV GIN_MODE=release

EXPOSE 8080

CMD ["ProjectTau"]
