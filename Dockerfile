# syntax=docker/dockerfile:1

FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS build
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
ARG VERSION=0.1.0
ARG COMMIT=unknown
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
    go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION} -X main.commit=${COMMIT}" \
    -o /out/farmhand ./cmd/farmhand

FROM alpine:3.20
RUN apk add --no-cache ca-certificates ipmitool \
    && addgroup -S farmhand \
    && adduser -S -G farmhand farmhand
COPY --from=build /out/farmhand /usr/local/bin/farmhand
USER farmhand
EXPOSE 8081
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1:8081/healthz || exit 1
ENTRYPOINT ["/usr/local/bin/farmhand"]
CMD ["serve"]
