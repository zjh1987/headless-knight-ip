FROM golang:1.27 AS build
WORKDIR /src
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags "-s -w" -o /out/headless-ip-server ./cmd/server

FROM alpine:3.20
RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /out/headless-ip-server /app/server
ENV LISTEN_ADDR=":8080" DATA_DIR="/data"
VOLUME ["/data"]
EXPOSE 8080
ENTRYPOINT ["/app/server"]
