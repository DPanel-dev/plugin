FROM --platform=$BUILDPLATFORM caddy:2.11.4-builder AS gateway
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH xcaddy build v2.11.4 \
    --with github.com/corazawaf/coraza-caddy/v2@v2.6.2 --output /usr/bin/caddy

FROM --platform=$BUILDPLATFORM node:22-alpine AS ui
WORKDIR /src
COPY package*.json ./
RUN npm ci --no-audit --no-fund
COPY material.js ./
RUN npm run build

FROM --platform=$BUILDPLATFORM golang:1.26-alpine AS manager
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum *.go ./
COPY app/ ./app/
COPY --from=ui /src/app/material.js ./app/material.js
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -o /out/dp-caddy-web .

FROM caddy:2.11.4-alpine
COPY --from=gateway /usr/bin/caddy /usr/bin/caddy
COPY --from=manager /out/dp-caddy-web /usr/bin/dp-caddy-web
EXPOSE 80 443 8080
ENTRYPOINT ["/usr/bin/dp-caddy-web"]
CMD []
