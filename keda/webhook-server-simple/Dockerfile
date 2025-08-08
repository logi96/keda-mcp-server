# Dockerfile for Container Intelligence Webhook Server
FROM golang:1.21-alpine AS builder

# Install dependencies
RUN apk add --no-cache git ca-certificates

WORKDIR /app

# Copy go.mod and go.sum (create minimal ones)
COPY go.mod ./

# Initialize go mod and get dependencies
RUN go mod tidy

# Copy source code
COPY . .

# Ensure all dependencies are available and build
RUN go mod tidy && CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o webhook-server .

# Final stage
FROM alpine:3.18

# Install ca-certificates for HTTPS requests
RUN apk --no-cache add ca-certificates curl

WORKDIR /root/

# Copy the binary from builder stage
COPY --from=builder /app/webhook-server .

# Expose webhook port
EXPOSE 9443

# Health check
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD curl -k https://localhost:9443/healthz || exit 1

# Run the webhook server
CMD ["./webhook-server"]