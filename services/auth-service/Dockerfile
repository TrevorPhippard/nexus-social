FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY proto ./proto
COPY services/auth-service ./services/auth-service
WORKDIR /app/services/auth-service
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/auth-service ./cmd/server

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/auth-service /bin/auth-service
ENTRYPOINT ["/bin/auth-service"]
