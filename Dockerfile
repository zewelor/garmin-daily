FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine@sha256:5f45016684b61f62471a0fb44e9f5db16a4583df2cd2897c8e601123415c124d AS build

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY cmd/garmin-daily/ ./cmd/garmin-daily/
COPY garmin/ ./garmin/
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /out/garmin-daily ./cmd/garmin-daily

FROM scratch

COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/garmin-daily /garmin-daily
COPY LICENSE /LICENSE

USER 65532:65532
ENTRYPOINT ["/garmin-daily"]
