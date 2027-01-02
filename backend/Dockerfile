# Set by buildx, not by us, so the two build stages below run natively instead of
# under emulation. Building this image needs buildx (see the README).
#
# Do not add a default here, or a fallback where it is used (#297). A default
# replaces the real value on every buildx build (docker/buildx#510). A fallback
# lets a build without buildx finish with a binary for the wrong architecture,
# which the check in stage 2 cannot see; without one it stops with a clear
# --platform error.
ARG BUILDPLATFORM

# ── Stage 1: Build frontend ───────────────────────────────────────────────────
#
# Pinned to BUILDPLATFORM: the output is static JS/CSS with no architecture of
# its own, so running node under emulation to produce identical bytes is pure
# cost. On an arm64 host building for amd64 this is the difference between a
# native npm build and an emulated one.
FROM --platform=$BUILDPLATFORM node:24-alpine AS frontend

WORKDIR /frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --prefer-offline

COPY frontend .
RUN npm run build

# ── Stage 2: Build Go binary ──────────────────────────────────────────────────
#
# Also pinned to BUILDPLATFORM, and cross-compiles instead. Go is a cross
# compiler by default and the binary is CGO_ENABLED=0, so targeting another
# architecture costs nothing — whereas emulating the whole toolchain under QEMU
# turns a two-minute compile into fifteen or more.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS gobuilder

WORKDIR /build

COPY backend/go.mod backend/go.sum ./
RUN go mod download

COPY backend .

# Overlay the compiled frontend into the embed path.
COPY --from=frontend /frontend/dist ./internal/ui/dist

# Supplied by the builder, not by us: for `--platform linux/arm64` these are
# linux, arm64 and "". TARGETVARIANT carries the ARM revision ("v7", "v6"),
# which Go wants as a bare number in GOARM, hence the ${...#v} strip. An empty
# GOARM/GOARCH is ignored by the toolchain, so a plain `docker build` with no
# --platform still produces a host-native binary exactly as before.
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT

RUN CGO_ENABLED=0 \
    GOOS=${TARGETOS:-linux} \
    GOARCH=${TARGETARCH} \
    GOARM=${TARGETVARIANT#v} \
    go build -trimpath -o /app ./cmd/server

# Fail the build here rather than at `docker run` on someone else's machine.
# Getting this wrong produces an image that looks correct, passes a build, and
# dies with "exec format error" only on the architecture we do not test on.
RUN set -eu; \
    got="$(go version -m /app | sed -n 's/.*GOARCH=//p' | head -1)"; \
    want="${TARGETARCH:-$(go env GOARCH)}"; \
    if [ "$got" != "$want" ]; then \
        echo "ERROR: built for GOARCH=$got but this image targets $want" >&2; \
        exit 1; \
    fi; \
    echo "binary GOARCH=$got matches target"

# ── Stage 3: Runtime ──────────────────────────────────────────────────────────
#
# Deliberately NOT pinned to BUILDPLATFORM — this stage must be the target
# architecture, since it is what actually ships. Its RUN steps (apk, adduser)
# are emulated when cross-building, which is fine: they are seconds of work,
# unlike the compilers above.
FROM alpine:3.23.5

# The source label is what lets GHCR link the published package to this
# repository (#530). Without it a package that a workflow creates for the first
# time is unlinked and private, and `docker pull` of the quick start fails with
# "unauthorized" for everyone. It does not make an existing package public:
# that is a setting on the package itself.
LABEL org.opencontainers.image.source="https://github.com/PubliciaLLC/go-help-desk" \
      org.opencontainers.image.description="Go Help Desk, a self-hosted help desk." \
      org.opencontainers.image.licenses="AGPL-3.0-only"

# ca-certificates only, and it is required: the server makes outbound HTTPS
# calls to the identity provider for OIDC discovery and JWKS, and Alpine ships
# no root store for Go's TLS stack to verify against.
#
# Nothing else belongs here. The binary is CGO_ENABLED=0 and never shells out,
# so any other package is reachable by an attacker who gets execution in this
# container without being reachable by the application.
RUN apk add --no-cache ca-certificates

# uid and gid are pinned: they own the files in every existing deployment's
# bind-mounted attachments directory, and docker-compose.yml's attachments-init
# uses the same numbers.
RUN addgroup -S -g 101 ghd && adduser -S -u 100 -G ghd ghd

WORKDIR /app
COPY --from=gobuilder /app /app/server

RUN mkdir -p /data/attachments && chown -R ghd:ghd /data

USER ghd

EXPOSE 8080

ENTRYPOINT ["/app/server"]
