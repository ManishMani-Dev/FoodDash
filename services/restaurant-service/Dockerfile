# ---- build stage ----
FROM golang:1.25-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
COPY . .
# Generate go.sum and fetch deps (no committed go.sum needed).
RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/app ./services/restaurant-service

# ---- run stage ----
FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/app /app/app
COPY --from=build /src/services/restaurant-service/migrations /app/migrations
ENTRYPOINT ["/app/app"]
