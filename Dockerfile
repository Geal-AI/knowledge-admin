# Build frontend
FROM node:22-alpine AS frontend-builder

WORKDIR /app/web

COPY web/package*.json ./
RUN npm ci

COPY web/ ./
RUN npm run build

# Build backend
FROM golang:1.25-alpine AS backend-builder

WORKDIR /app

# Install git for go mod download
RUN apk add --no-cache git

COPY go.mod go.sum ./
RUN go mod download

COPY . .
COPY --from=frontend-builder /app/web/dist ./web/dist

RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-w -s" -o /server ./cmd/server

# Runtime image
FROM alpine:3.21

RUN apk add --no-cache ca-certificates git tzdata

# Create non-root user
RUN addgroup -g 1000 app && \
    adduser -u 1000 -G app -s /bin/sh -D app

WORKDIR /app

COPY --from=backend-builder /server .
COPY --from=frontend-builder /app/web/dist ./web/dist

# Create data directory and configure git for the app user
RUN mkdir -p /data && chown -R app:app /data && \
    mkdir -p /home/app && chown -R app:app /home/app

USER app

# Configure git identity (can be overridden via env vars)
RUN git config --global user.email "knowledge-admin@geal.ai" && \
    git config --global user.name "Geal Knowledge Admin"

ENV PORT=8080
ENV DATA_DIR=/data
ENV DATABASE_PATH=/data/knowledge-admin.db
ENV REPOS_DIR=/data/repos

EXPOSE 8080

ENTRYPOINT ["/app/server"]
