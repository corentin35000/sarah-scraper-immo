# --- compilation ---
FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/immo-scraper ./cmd/scraper

# --- image finale (binaire seul, ~20 Mo) ---
FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata
COPY --from=build /out/immo-scraper /usr/local/bin/immo-scraper
WORKDIR /app
COPY config/config.yaml /app/config/config.yaml
USER nobody
ENTRYPOINT ["immo-scraper"]
CMD ["-config", "/app/config/config.yaml"]
