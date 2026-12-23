# Unagikuma from source: docker build -t unagikuma .
#
#   docker run -d --name unagikuma --restart unless-stopped -p 8077:8077 -v unagikuma-data:/data unagikuma
#
# No image is published for now; build it from this source tree.
#
# The data (databases, key, monitors.conf) is the /data volume. ICMP ping
# needs `--cap-add NET_RAW`; without it a ping check knocks on TCP ports.
# The image runs as an unprivileged user; to listen below port 1024 use a
# published port instead (-p 443:8077).

FROM golang:1.27.5-alpine AS build
WORKDIR /src
# go.mod and go.sum first: the module download is cached until they change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=docker
RUN CGO_ENABLED=0 GOAMD64=v1 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/unagikuma ./cmd/unagikuma

FROM alpine:3.22
LABEL org.opencontainers.image.title="Unagikuma" \
      org.opencontainers.image.description="Self-hosted monitoring and alerting" \
      org.opencontainers.image.source="https://github.com/githubflyideas/Unagikuma"
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -S -g 10001 unagikuma \
 && adduser -S -u 10001 -G unagikuma -h /data unagikuma \
 && mkdir -p /data && chown unagikuma:unagikuma /data
COPY --from=build /out/unagikuma /usr/local/bin/unagikuma
ENV UNAGIKUMA_DATA=/data UNAGIKUMA_LISTEN=:8077 UNAGIKUMA_SETUP_TOKEN_LOG=1 TZ=Asia/Tokyo
USER 10001:10001
VOLUME /data
EXPOSE 8077
HEALTHCHECK --interval=30s --timeout=5s --start-period=20s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8077/healthz || exit 1
ENTRYPOINT ["unagikuma", "server"]
