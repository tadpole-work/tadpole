FROM --platform=$BUILDPLATFORM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
ENV GODEBUG=http2client=0 GOFLAGS=-mod=readonly
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download || (sleep 5 && go mod download) || (sleep 15 && go mod download)
COPY cmd ./cmd
COPY internal ./internal
COPY pkg ./pkg
COPY seeds ./seeds
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    mkdir /data && CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/tadpole ./cmd/tadpole

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/tadpole /tadpole
COPY --from=build --chown=65532:65532 /data /data
EXPOSE 8081
USER nonroot:nonroot
ENV TADPOLE_HOME=/data
VOLUME /data
ENTRYPOINT ["/tadpole"]
CMD ["serve"]
