FROM golang:1.23-alpine AS builder
WORKDIR /app
COPY go.work* ./
COPY pkg ./pkg
COPY proto ./proto
COPY services/profile-service ./services/profile-service
WORKDIR /app/services/profile-service
RUN CGO_ENABLED=0 GOOS=linux go build -o /bin/profile-service ./cmd/server

FROM alpine:3.20
RUN apk --no-cache add ca-certificates
COPY --from=builder /bin/profile-service /bin/profile-service
ENTRYPOINT ["/bin/profile-service"]
