FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /sugarcubes .

FROM alpine:3.20
RUN apk add --no-cache ca-certificates tzdata && mkdir -p /data
COPY --from=build /sugarcubes /sugarcubes
ENV PORT=8080 DB_PATH=/data/sugarcubes.db TZ=Asia/Jakarta COOKIE_SECURE=true
EXPOSE 8080
VOLUME /data
CMD ["/sugarcubes"]
