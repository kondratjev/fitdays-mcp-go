# Static Go binary: no runtime or node_modules in the final image.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /fitdays-mcp ./cmd/fitdays-mcp

FROM alpine:3.25
LABEL io.modelcontextprotocol.server.name="io.github.kondratjev/fitdays-mcp-go"
RUN apk add --no-cache tzdata ca-certificates \
    && adduser -D -u 10001 -h /home/app app \
    && mkdir -p /home/app/.fitdays-mcp \
    && chown -R app:app /home/app
ENV HOME=/home/app
WORKDIR /app
COPY --from=build /fitdays-mcp /app/fitdays-mcp
# Credentials and tokens live in ~/.fitdays-mcp/config.json; mount it as a volume.
VOLUME /home/app/.fitdays-mcp
USER app
# stdio by default; set PORT=8000 to serve HTTP.
EXPOSE 8000
ENTRYPOINT ["/app/fitdays-mcp"]
