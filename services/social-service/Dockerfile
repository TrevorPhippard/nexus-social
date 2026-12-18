FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY proto ./proto
COPY services/social-service ./services/social-service
WORKDIR /app/services/social-service
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/social-service ./cmd/server

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/social-service /bin/social-service
ENTRYPOINT ["/bin/social-service"]
