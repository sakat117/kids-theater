# Build stage: compile the statically-linked Go binary
FROM golang:1.25-alpine AS builder

WORKDIR /app

# Copy dependency manifests
COPY go.mod go.sum ./
RUN go mod download

# Copy the codebase
COPY . .

# Build the web-app server binary (disable CGO for a portable static binary)
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o web-app-bin ./web-app

# Run stage: use a lightweight and secure runner environment
FROM alpine:3.19
RUN apk --no-cache add ca-certificates

WORKDIR /app
COPY --from=builder /app/web-app-bin .

# Cloud Run defaults to exposing port 8080
EXPOSE 8080

# Run the server
CMD ["./web-app-bin"]
