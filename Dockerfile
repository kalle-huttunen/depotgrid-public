# syntax=docker/dockerfile:1.7

FROM node:22-alpine AS web-builder
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
COPY web/ ./
RUN npm run build

FROM golang:1.23-alpine AS go-builder
ENV GOTOOLCHAIN=auto
ENV CGO_ENABLED=0
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY gen/ ./gen/
COPY pkg/ ./pkg/
COPY cmd/ ./cmd/
COPY services/ ./services/
COPY migrations/ ./migrations/
ARG SERVICE_PATH=./services/web-bff/cmd/server
RUN go build -trimpath -ldflags="-s -w" -o /out/server "${SERVICE_PATH}"

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
USER 65532:65532
COPY --from=go-builder /out/server /app/server
COPY --from=web-builder /src/web/dist /app/web-dist
COPY migrations/ /app/migrations/
ENV WEB_DIST_DIR=/app/web-dist
EXPOSE 8080
ENTRYPOINT ["/app/server"]
