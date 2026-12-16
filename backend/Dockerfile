# SPJ_GROUP_DUET API. Built by deploy/docker-compose.yml; see "Server setup" in README.md.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -tags timetzdata -ldflags="-s -w" -o /out/api ./cmd/api

FROM alpine:3.22
# The alpine base already has the CA certificates; time zone data is built into the binary.
RUN adduser -D -H -u 10001 app
# pg_dump, pg_restore and psql for the Database Backup screen; the major version matches the db service.
RUN apk add --no-cache postgresql17-client
COPY --from=build /out/api /usr/local/bin/api
USER app
WORKDIR /home/app
# A server must say APP_ENV=staging or production; a missing or empty one stops the API instead of
# running as development.
ENV HTTP_ADDR=:8080 REQUIRE_SERVER_PROFILE=true
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s \
  CMD wget -qO- http://127.0.0.1:8080/api/v1/health >/dev/null || exit 1
# Settings come from environment variables; there is no .env file in the image.
ENTRYPOINT ["api"]
