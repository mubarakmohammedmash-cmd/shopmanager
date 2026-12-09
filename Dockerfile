FROM golang:1.26-bookworm AS builder
WORKDIR /src
COPY backend/go.mod backend/go.sum ./
RUN go mod download
COPY backend/*.go backend/schema.sql ./
RUN CGO_ENABLED=0 GOOS=linux go build -o /server .

FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y ca-certificates && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=builder /server /app/server
COPY --from=builder /src/schema.sql /app/schema.sql
ENV PORT=8080
EXPOSE 8080
CMD ["/app/server"]
