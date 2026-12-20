# 1. Build stage
FROM golang:1.27.5-alpine AS builder

WORKDIR /app

# Copy go files
COPY go.mod go.sum ./

# Download dependencies with retry and direct fallback
RUN go mod download || GOPROXY=direct go mod download

# Copy source code
COPY . .

# Static binary, so it runs on a minimal image with no C library
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o reflecta-api ./cmd/server


# 2. Run stage: minimal image (no shell or package manager), running as a non-root user
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /app

COPY --from=builder /app/reflecta-api .

EXPOSE 4000

USER nonroot:nonroot

ENTRYPOINT ["/app/reflecta-api"]
