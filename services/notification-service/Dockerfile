FROM golang:1.25-alpine AS build
RUN apk add --no-cache git
WORKDIR /src
COPY . .
RUN go mod tidy
RUN CGO_ENABLED=0 GOOS=linux go build -o /out/app ./services/notification-service

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/app /app/app
ENTRYPOINT ["/app/app"]
