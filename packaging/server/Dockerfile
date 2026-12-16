FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /quasar-bridge ./cmd/quasar-bridge

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /quasar-bridge /quasar-bridge
USER 65532:65532
WORKDIR /data
EXPOSE 8443
ENTRYPOINT ["/quasar-bridge"]
CMD ["-config", "/config/config.json"]
