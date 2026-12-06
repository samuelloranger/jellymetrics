# syntax=docker/dockerfile:1

# JellyMetrics ships as one distroless container: the Svelte app is embedded in
# the Go binary, and /data is the only writable path. See docs/deployment.md.

FROM --platform=$BUILDPLATFORM oven/bun:1 AS web
WORKDIR /src/web
# Copy the lockfile with the manifest first so dependency layers cache.
COPY web/package.json web/bun.lock ./
RUN bun install --frozen-lockfile
COPY web/ ./
# verify-build fails the image if /api or image-proxy paths enter the precache.
RUN bun run build

FROM --platform=$BUILDPLATFORM golang:1.27.4 AS build
# BuildKit sets these for each target platform; the build stages stay on the
# runner's native arch and the static binary is cross-compiled here. That keeps
# the arm64 half of a multi-arch publish out of QEMU.
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
# Created here so the final stage can copy it with nonroot ownership.
RUN mkdir -p /out/data
ARG VERSION=dev
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
      -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/jellymetrics ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/jellymetrics /jellymetrics
COPY --from=build --chown=nonroot:nonroot /out/data /data
VOLUME /data
EXPOSE 8080
USER nonroot:nonroot
# The binary is its own health probe: distroless has no curl or wget.
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/jellymetrics", "healthcheck"]
ENTRYPOINT ["/jellymetrics"]
CMD ["serve"]
