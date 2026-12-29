# syntax=docker/dockerfile:1

# Both build stages run on the build machine's own architecture. Go
# cross-compiles for the target, so multi-platform builds need no emulation.
FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src/ui
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --ignore-scripts
COPY ui/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ui_embed.go ./
COPY cmd/ cmd/
COPY internal/ internal/
COPY --from=ui /src/ui/dist/ ui/dist/
ARG TARGETOS TARGETARCH
ARG VERSION=dev COMMIT=unknown BUILD_DATE=unknown
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
      -ldflags "-s -w \
        -X github.com/prasenjit-net/openid-connect-server/internal/version.Version=$VERSION \
        -X github.com/prasenjit-net/openid-connect-server/internal/version.Commit=$COMMIT \
        -X github.com/prasenjit-net/openid-connect-server/internal/version.BuildDate=$BUILD_DATE" \
      -o /out/openid-connect-server . \
    && mkdir -m 0700 -p /rootfs/data

FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/openid-connect-server /usr/local/bin/openid-connect-server
# A new named volume copies this directory's owner and mode.
COPY --from=build --chown=65532:65532 /rootfs/ /
WORKDIR /app
ENV APP_STORAGE_DATADIR=/data
USER 65532:65532
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --start-interval=2s \
  CMD ["/usr/local/bin/openid-connect-server", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/openid-connect-server"]
CMD ["serve"]
