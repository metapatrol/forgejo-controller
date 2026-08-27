FROM zot.metapatrol.local/library/golang:1.25-alpine AS builder

ARG VERSION=dev
ARG COMMIT=unknown
ARG BUILT_AT=unknown

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION} -X main.commit=${COMMIT} -X main.builtAt=${BUILT_AT}" \
    -o /platformd ./cmd/platformd

FROM gcr.io/distroless/static:nonroot
COPY --from=builder /platformd /platformd
ENTRYPOINT ["/platformd"]
