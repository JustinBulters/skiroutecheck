# syntax=docker/dockerfile:1

# ---- build ----
# Runs on the build machine's own platform and cross-compiles (no emulation needed).
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOFLAGS=-trimpath
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev
ARG TARGETOS=linux TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -ldflags "-s -w -buildid= -X main.version=${VERSION}" -o /out/skiroutecheck ./cmd/skiroutecheck \
 && mkdir -p /out/data

# ---- run ----
# distroless: no shell, no package manager; runs as uid/gid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/skiroutecheck /skiroutecheck
COPY --from=build --chown=65532:65532 /out/data /data
USER 65532:65532
ENV LISTEN_ADDR=:8080 DATA_DIR=/data
EXPOSE 8080
VOLUME ["/data"]
HEALTHCHECK --interval=60s --timeout=5s --start-period=10s --retries=3 CMD ["/skiroutecheck", "healthcheck"]
ENTRYPOINT ["/skiroutecheck"]
