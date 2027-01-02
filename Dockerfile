# syntax=docker/dockerfile:1

# ---- builder: compiles both api and worker binaries into a single image ----
FROM golang:1.27-alpine AS builder
WORKDIR /src

# Cache dependencies separately from source for faster rebuilds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker

# ---- final: tiny, no shell, runs as non-root; same image runs /api or /worker ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=builder /out/api /api
COPY --from=builder /out/worker /worker
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/api"]
