FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /ai-agent ./cmd/ai-agent

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app
WORKDIR /app
COPY --from=build /ai-agent ./ai-agent
COPY db/migrations ./db/migrations
USER app
EXPOSE 8091
ENTRYPOINT ["/app/ai-agent"]
CMD ["start"]
