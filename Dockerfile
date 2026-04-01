FROM node:20-alpine AS css
WORKDIR /build/internal/web
COPY internal/web/package.json internal/web/package-lock.json ./
RUN npm ci
COPY internal/web/tailwind.config.js ./
COPY internal/web/static/input.css ./static/
COPY internal/web/templates/ ./templates/
RUN npx tailwindcss -c tailwind.config.js \
    -i ./static/input.css \
    -o ./static/tailwind.css --minify

FROM golang:1.22-alpine AS builder
RUN apk add --no-cache ca-certificates
WORKDIR /build
COPY go.mod go.sum ./
RUN go mod download
COPY . ./
COPY --from=css /build/internal/web/static/tailwind.css ./internal/web/static/tailwind.css
RUN CGO_ENABLED=0 GOOS=linux go build -ldflags="-s -w" -o homeplate ./cmd/homeplate

FROM scratch
COPY --from=builder /build/homeplate /homeplate
COPY --from=builder /build/assets /assets
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
ENV MLB_DATA_DIR=/data
ENV MLB_PORT=8080
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/homeplate"]
