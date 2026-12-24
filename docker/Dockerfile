# The production image: one program of about 10 MB (API, public CV pages, website, admin) on top of
# a tiny system. Build it from the repository's root:
#
#   docker build -f docker/Dockerfile -t pwb .
#
# On Railway: RAILWAY_DOCKERFILE_PATH=docker/Dockerfile, pre-deploy command "pwb release",
# health check path /api/v1/ping/.

# --- 1. The website ------------------------------------------------------------------------------
FROM node:24-alpine AS website
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
# (the CV pages' styles are made from the server's templates)
COPY server/internal/web/ /src/server/internal/web/
RUN npm run build

# --- 2. The program, with the website inside -------------------------------------------------------
FROM golang:1.26-alpine AS program
WORKDIR /src
COPY server/go.mod server/go.sum ./
RUN go mod download
COPY server/ ./
COPY --from=website /src/web/dist ./internal/web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /pwb .

# --- 3. What runs: busybox gives `railway ssh` a shell -----------------------------------------------
FROM busybox:1.37-musl
COPY --from=program /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=program /pwb /bin/pwb
USER 1000
EXPOSE 8000
CMD ["pwb", "serve"]
