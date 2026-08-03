# Multi-stage: build the coordinator binary, then copy it into a minimal runtime.
FROM golang:1.26-alpine AS build
WORKDIR /src
RUN apk add --no-cache ca-certificates
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/coordinator ./cmd/coordinator

FROM alpine:3.21
RUN apk add --no-cache ca-certificates \
    && adduser -D -u 10001 -h /home/pingr pingr
USER pingr
COPY --from=build /out/coordinator /usr/local/bin/coordinator
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/coordinator"]
