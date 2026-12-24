# syntax=docker/dockerfile:1

# --- Target 1: Aionis Go API Server ---
FROM golang:1.26.12-alpine AS go-builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/aionis-server ./cmd/aionis-server

FROM alpine:3.21 AS aionis-server
RUN apk add --no-cache ca-certificates wget
WORKDIR /app
COPY --from=go-builder /out/aionis-server /usr/local/bin/aionis-server
COPY database_setup.sql ./database_setup.sql
EXPOSE 8080
ENTRYPOINT ["aionis-server"]

# --- Target 2: Persistent Python AI Worker ---
FROM python:3.11-slim AS worker
WORKDIR /app
COPY requirements.txt ./
RUN pip install --no-cache-dir -r requirements.txt
COPY internal ./internal
EXPOSE 8091
CMD ["python", "-m", "uvicorn", "internal.knowledge.python.worker_server:app", "--host", "0.0.0.0", "--port", "8091"]

# --- Target 3: Remote Authenticated MCP Gateway ---
FROM python:3.11-slim AS mcp-gateway
WORKDIR /app
COPY internal/mcp/requirements.txt ./internal/mcp/requirements.txt
RUN pip install --no-cache-dir -r internal/mcp/requirements.txt
COPY internal/mcp ./internal/mcp
EXPOSE 8092
CMD ["python", "-m", "internal.mcp.server", "--transport", "sse", "--host", "0.0.0.0", "--port", "8092"]
