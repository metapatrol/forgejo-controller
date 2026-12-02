# Public base images, so that `docker build .` works anywhere. A build that
# should pull through a registry mirror passes its own:
#
#   --build-arg GO_IMAGE=registry.example.com/library/golang:1.27-alpine
ARG GO_IMAGE=docker.io/library/golang:1.27-alpine
ARG RUNTIME_IMAGE=gcr.io/distroless/static:nonroot

FROM ${GO_IMAGE} AS builder

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILT_AT=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.builtAt=${BUILT_AT}" \
    -o /forgejo-controller ./cmd/forgejo-controller

FROM ${RUNTIME_IMAGE}
COPY --from=builder /forgejo-controller /forgejo-controller
ENTRYPOINT ["/forgejo-controller"]
