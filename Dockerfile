FROM golang:alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -o /app/server ./cmd/server

FROM alpine:latest

RUN apk add --no-cache ca-certificates

WORKDIR /app
COPY --from=builder /app/server ./server
COPY local.yaml ./local.yaml

RUN mkdir -p /app/storage/thumbs

EXPOSE 8000
CMD ["./server"]
