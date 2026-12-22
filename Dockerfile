# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS build
ARG TARGETOS TARGETARCH VERSION=0.1.0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY internal ./internal
RUN --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath \
    -ldflags="-s -w -X marketsmcp/internal/app.Version=$VERSION" \
    -o /out/marketsmcp . && mkdir /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/marketsmcp /marketsmcp
COPY --from=build --chown=nonroot:nonroot /out/data /data
COPY LICENSE THIRD_PARTY_NOTICES.md /
ENV MARKETSMCP_ADDR=0.0.0.0:8733 MARKETSMCP_DATA=/data
EXPOSE 8733
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s CMD ["/marketsmcp", "-health"]
ENTRYPOINT ["/marketsmcp"]
