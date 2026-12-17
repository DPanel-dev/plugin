FROM --platform=$BUILDPLATFORM node:22-alpine AS frontend

WORKDIR /build/app
COPY app/package.json ./
RUN npm install --no-audit --no-fund
COPY app/ ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS backend
ARG TARGETOS TARGETARCH

WORKDIR /build/server
COPY server/go.mod server/main.go ./
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/example .

FROM alpine:3.21
RUN apk add --no-cache socat
WORKDIR /app
COPY --from=backend /out/example ./example
COPY --from=frontend /build/app/dist ./asset
CMD ["./example"]
