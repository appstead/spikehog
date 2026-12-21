# syntax=docker/dockerfile:1
#
# spikehog image. Build from the repository root:
#   docker build -f spikehog/Dockerfile -t spikehog .
#
# Same approach as the upstream Blocky Dockerfile: compile natively and
# cross-compile to the target platform (CGO-free), final stage is `scratch`.

# ----------- stage: web UI (platform-independent files, built once on the build machine)
# Base images are pinned by version and digest, so a build is reproducible.
FROM --platform=$BUILDPLATFORM node:24.24.0-alpine@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS web
WORKDIR /web
COPY spikehog/panel/web/package.json spikehog/panel/web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY spikehog/panel/web/ ./
RUN npm run build -- --outDir /web/dist

# ----------- stage: build
# The Go version here is the release toolchain; spikehog-image.yml reads it for govulncheck.
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS build
RUN apk add --no-cache make coreutils libcap

ARG GOPROXY=""

ENV GO_SKIP_GENERATE=1 \
  GO_BUILD_FLAGS="-tags static -v" \
  CGO_ENABLED=0 \
  BINARY_NAME=spikehog \
  BIN_USER=100 \
  BIN_AUTOCAB=1 \
  BIN_OUT_DIR="/bin" \
  GOPROXY=$GOPROXY

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG VERSION=dev
ARG BUILD_TIME
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

# CA roots and tzdata are compiled into the binary (main_static.go), so
# `scratch` needs nothing else.
RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT#v} \
  make build BINARY_NAME=spikehog VERSION=${VERSION} \
  BUILD_TIME=${BUILD_TIME:-$(date --iso-8601=seconds)}

# the web panel: a second, independent binary (see spikehog/panel) with the UI embedded
COPY --from=web /web/dist spikehog/panel/ui/dist
RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT#v} \
  go build -trimpath -ldflags="-s -w -X github.com/0xERR0R/blocky/spikehog/panel.version=${VERSION}" \
  -o /bin/spikehog-panel ./spikehog/cmd/spikehog-panel

# starts Blocky with config.yml plus the panel's settings, and restarts it when they change
RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT#v} \
  go build -trimpath -ldflags="-s -w" -o /bin/spikehog-dns ./spikehog/cmd/spikehog-dns

# the DHCP server spikehog-dns starts once the panel sets it up; ports 67 and 68 need the capability, permitted
# only (as Blocky's), so a container that dropped it still starts
RUN GOOS=${TARGETOS} GOARCH=${TARGETARCH} GOARM=${TARGETVARIANT#v} \
  go build -trimpath -ldflags="-s -w" -o /bin/spikehog-dhcp ./spikehog/cmd/spikehog-dhcp \
  && setcap 'cap_net_bind_service=+p' /bin/spikehog-dhcp

# Writable mount points. Docker copies an image directory's ownership to a
# fresh named volume mounted over it.
RUN mkdir -p /seed/data/lists && cp -r spikehog/config /seed/config

# ----------- stage: final
FROM scratch

ARG VERSION=dev
ARG BUILD_TIME

LABEL org.opencontainers.image.title="spikehog" \
  org.opencontainers.image.description="Network-wide blocker for ads, trackers, phishing and malware (DNS)" \
  org.opencontainers.image.licenses="Apache-2.0" \
  org.opencontainers.image.version="${VERSION}" \
  org.opencontainers.image.created="${BUILD_TIME}" \
  org.opencontainers.image.source="https://github.com/appstead/spikehog" \
  org.opencontainers.image.base.name="https://github.com/0xERR0R/blocky"

COPY <<'EOF' /etc/passwd
spikehog:x:100:0:spikehog:/app:/sbin/nologin
EOF
COPY <<'EOF' /etc/group
spikehog:x:100:
EOF

USER 100
WORKDIR /app

COPY --from=build /bin/spikehog /app/spikehog
COPY --from=build /bin/spikehog-panel /app/spikehog-panel
COPY --from=build /bin/spikehog-dns /app/spikehog-dns
COPY --from=build /bin/spikehog-dhcp /app/spikehog-dhcp
# COPY resets ownership to root unless --chown is given
COPY --from=build --chown=100:100 /seed/config /app/config
COPY --from=build --chown=100:100 /seed/data /app/data

ENV BLOCKY_CONFIG_FILE=/app/config/config.yml

EXPOSE 53/udp 53/tcp 8080/tcp 8443/tcp

ENTRYPOINT ["/app/spikehog-dns"]

HEALTHCHECK --start-period=1m --timeout=3s CMD ["/app/spikehog", "healthcheck"]
