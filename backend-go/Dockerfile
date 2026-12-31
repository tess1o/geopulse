# Build context: this directory. The result is one static binary, and the programs of PostgreSQL that full backups need.
# The compiler runs on the machine that builds and makes the program for the platform of the image.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
ARG VERSION=dev TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /geopulse ./cmd/geopulse

FROM alpine:3.24
LABEL org.opencontainers.image.source="https://github.com/tess1o/geopulse"
# curl is for the healthcheck in the docker-compose files of the users, which the image of the Java backend answers too (parity/dropin.sh).
# pg_dump and pg_restore must be of the version of the server. Both are there (/usr/libexec/postgresqlNN), as in the image of the Java backend.
RUN apk add --no-cache ca-certificates curl postgresql17-client postgresql18-client && mkdir -p /data/geopulse-backups && chmod 777 /data/geopulse-backups
COPY --from=build /geopulse /usr/local/bin/geopulse
# Collect at half the default heap growth: the live heap is small, so the extra collections are cheap.
ENV GOGC=50
EXPOSE 8080
USER 1001
ENTRYPOINT ["geopulse"]
