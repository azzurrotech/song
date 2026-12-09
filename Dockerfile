# syntax=docker/dockerfile:1
# song — multi-stage, non-root build.
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s" -o /out/song .

FROM alpine:3.21
RUN addgroup -S song && adduser -S -G song -H song \
    && mkdir -p /data && chown -R song:song /data
COPY --from=build /out/song /usr/local/bin/song
USER song
WORKDIR /data
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/song"]
CMD ["-config", "/data/config.json"]
