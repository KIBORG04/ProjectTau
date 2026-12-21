FROM golang:1.25-alpine AS builder
WORKDIR /usr/src/taustats

ENV CGO_ENABLED=0

COPY go.mod go.sum ./
RUN go mod download && go mod verify

COPY . .
RUN go build -v -o /out/ ./cmd/ProjectTau ./cmd/online_stats ./cmd/ProjectTauBot

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 taustats

WORKDIR /usr/src/taustats

COPY --from=builder /out/ /usr/local/bin/
COPY web/templates ./web/templates
COPY web/static ./web/static

RUN mkdir -p /usr/src/taustats/web/static/data /usr/src/taustats/data /usr/src/taustats/config \
	&& chown -R taustats:taustats /usr/src/taustats

ENV GIN_MODE=release
USER taustats

EXPOSE 8080

CMD ["ProjectTau"]
