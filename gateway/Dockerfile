FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY proto ./proto
COPY gateway ./gateway
WORKDIR /app/gateway
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/gateway ./cmd/gateway

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/gateway /bin/gateway
ENTRYPOINT ["/bin/gateway"]
