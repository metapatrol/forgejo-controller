# The toolchain comes from the internal registry's mirror (see .forgejo/README.md);
# a build outside the network passes the public one:
#
#   --build-arg GO_IMAGE=docker.io/library/golang:1.26-alpine
ARG GO_IMAGE=zot.metapatrol.local/library/golang:1.26-alpine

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
    -o /forge-operator ./cmd/forge-operator

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /forge-operator /forge-operator
ENTRYPOINT ["/forge-operator"]
