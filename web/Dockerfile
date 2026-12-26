# Caddy with the built chat page inside it. Build from the repository root.
FROM node:24-alpine AS build
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-fund --no-audit
COPY web ./
RUN npm run build

FROM caddy:2-alpine
COPY Caddyfile /etc/caddy/Caddyfile
COPY --from=build /web/dist /srv
# Healthy means Caddy has the page and can reach the server.
HEALTHCHECK --interval=10s --timeout=5s --start-period=20s --start-interval=1s \
  CMD wget -qO /dev/null http://127.0.0.1:8082/index.html && wget -qO /dev/null http://127.0.0.1:8082/api/health
