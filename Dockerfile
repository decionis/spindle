# Spindle gateway image. Static binary on distroless, running as non-root.
#   docker build -t spindle --build-arg VERSION=$(git describe --tags --always) .
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/spindle ./cmd/spindle \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/spindle /usr/bin/spindle
# A named volume mounted here inherits this owner, so the gateway can write it.
COPY --from=build --chown=65532:65532 /out/data /data
USER nonroot
EXPOSE 7331
ENTRYPOINT ["/usr/bin/spindle"]
CMD ["help"]
