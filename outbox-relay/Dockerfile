FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY outbox-relay ./outbox-relay
WORKDIR /app/outbox-relay
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/outbox-relay ./cmd/relay

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/outbox-relay /bin/outbox-relay
ENTRYPOINT ["/bin/outbox-relay"]
