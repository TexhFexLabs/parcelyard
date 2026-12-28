# Builds on the architecture of this computer, the program is made for the target platform.
FROM --platform=$BUILDPLATFORM node:26-alpine AS ui
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npx ng build

FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH VERSION=dev
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ cmd/
COPY internal/ internal/
COPY deploy/licenses.sh deploy/
COPY --from=ui /src/internal/ui/dist/ internal/ui/dist/
# The number of packages and the names of those that are through: install.sh shows the progress with them.
RUN --mount=type=cache,target=/root/.cache/go-build \
    export CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH; \
    echo "packages: $(go list -deps ./cmd/parcelyard | wc -l)" && \
    go build -v -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /out/parcelyard ./cmd/parcelyard && \
    mkdir /out/data && sh deploy/licenses.sh > /out/licenses.txt

# The connector for Cloudflare Tunnel, by Cloudflare, Apache License 2.0. Only runs if you choose that way.
FROM cloudflare/cloudflared:2026.12.2 AS cloudflared

# Holds only certificates, time zones and the user 65532. No shell.
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/parcelyard /usr/local/bin/parcelyard
COPY --from=cloudflared /usr/local/bin/cloudflared /usr/local/bin/cloudflared
COPY --from=build /out/licenses.txt /usr/share/doc/parcelyard/
COPY LICENSE /usr/share/doc/parcelyard/
COPY --from=build --chown=65532:65532 /out/data /data
ENV PARCELYARD_DATA=/data HOME=/tmp
VOLUME /data
# 8080: the administration and shares in the home network. 8081: only for a proxy of your own.
EXPOSE 8080 8081
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/usr/local/bin/parcelyard", "health"]
ENTRYPOINT ["/usr/local/bin/parcelyard"]
CMD ["serve"]
