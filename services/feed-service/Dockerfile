FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY proto ./proto
COPY services/feed-service ./services/feed-service
WORKDIR /app/services/feed-service
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/feed-service ./cmd/server

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/feed-service /bin/feed-service
ENTRYPOINT ["/bin/feed-service"]
