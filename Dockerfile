FROM golang:1.27.4-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/bunker/*.go ./cmd/bunker/
RUN CGO_ENABLED=0 go test -mod=readonly ./cmd/bunker && \
    CGO_ENABLED=0 go build -mod=readonly -trimpath -o /bunker ./cmd/bunker

FROM tailscale/tailscale:v1.106.4@sha256:f35eb2bb8142b452a8f3bd04b163406200c3a28cb11437b539efdec9bad23a9c AS tailscale
FROM alpine:3.23 AS tools
RUN apk add --no-cache age python3 ca-certificates
COPY --from=tailscale /usr/local/bin/tailscaled /usr/local/bin/tailscale /usr/local/bin/
COPY scripts/maintenance.py scripts/container_tasks.py /opt/signer/
ENTRYPOINT ["python3", "-B", "/opt/signer/container_tasks.py"]

FROM scratch AS bunker
COPY --from=tools /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /bunker /bunker
ENTRYPOINT ["/bunker"]
