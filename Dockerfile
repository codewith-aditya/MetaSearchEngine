# syntax=docker/dockerfile:1
#
# metasucherengine — multi-stage image.
#
# The binary is static (CGO_ENABLED=0) and the templates/CSS are embedded with
# go:embed, so the runtime layer needs nothing but the binary, settings.yml and
# a CA bundle.

# ---------------------------------------------------------------- build stage
# Pinned to the toolchain that go.mod requires (`go 1.27.0`). An older tag
# refuses to build, so bump this tag together with the `go` directive.
FROM golang:1.27-alpine AS build

WORKDIR /src

ENV CGO_ENABLED=0 \
    GOOS=linux

# Modules first: this layer survives source edits.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/metasucherengine ./cmd/metasucherengine

# -------------------------------------------------------------- runtime stage
FROM alpine:3.21 AS runtime

# ca-certificates: outbound TLS towards the engines.
# BusyBox wget is already in the base image and serves the healthcheck.
RUN apk add --no-cache ca-certificates tzdata \
 && addgroup -g 1000 -S metasucherengine \
 && adduser -u 1000 -S -G metasucherengine -H -s /sbin/nologin metasucherengine

COPY --from=build /out/metasucherengine /metasucherengine
COPY settings.yml /etc/metasucherengine/settings.yml
RUN chown -R root:root /metasucherengine /etc/metasucherengine \
 && chmod 0755 /metasucherengine \
 && chmod 0644 /etc/metasucherengine/settings.yml

# The shipped settings.yml binds 127.0.0.1, which is unreachable from outside a
# container. Default to 0.0.0.0 here; it can still be overridden at run time
# with `-b <addr>` (flags win over the environment, see cmd/metasucherengine/main.go).
ENV METASUCHERENGINE_BIND_ADDRESS=0.0.0.0

USER metasucherengine:metasucherengine

EXPOSE 8888
STOPSIGNAL SIGTERM

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8888/healthz || exit 1

ENTRYPOINT ["/metasucherengine", "-c", "/etc/metasucherengine/settings.yml"]
