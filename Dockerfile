# Build stage
FROM golang:1.22-alpine AS builder

WORKDIR /app

# Copy dependency files and download
COPY go.mod go.sum ./
RUN go mod download

# Copy source code
COPY . .

# Build the server
RUN CGO_ENABLED=0 GOOS=linux go build -o trucker ./cmd/server/main.go

# Final stage
FROM alpine:latest

WORKDIR /app

# Copy the binary from builder
COPY --from=builder /app/trucker .

# Copy static assets and templates
COPY --from=builder /app/web ./web

# Create replays directory
RUN mkdir replays

# Expose port
EXPOSE 5656

# Run the binary
CMD ["./trucker"]
