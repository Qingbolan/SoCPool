FROM node:22.16.0-alpine AS ui
WORKDIR /src/web
COPY web/package*.json ./
RUN npm ci
COPY web/ ./
COPY docs/openapi.json /src/docs/openapi.json
RUN npm run build
FROM golang:1.26.11-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /src/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -o /out/gateway ./cmd/gateway && CGO_ENABLED=0 go build -trimpath -o /out/mock ./cmd/mock
FROM alpine:3.22.0
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 socpool
WORKDIR /app
COPY --from=build /out/ /app/
COPY configs/ /app/configs/
USER socpool
EXPOSE 8080
ENTRYPOINT ["/app/gateway"]
CMD ["-config", "/app/configs/compose.yaml"]
