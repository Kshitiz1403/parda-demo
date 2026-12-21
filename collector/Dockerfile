FROM golang:1.27 AS build
WORKDIR /src
COPY builder.yaml .
RUN CGO_ENABLED=0 go run go.opentelemetry.io/collector/cmd/builder@v0.167.0 --config builder.yaml

FROM gcr.io/distroless/static-debian12
COPY --from=build /src/build/demo-collector /demo-collector
COPY config.yaml /config.yaml
ENTRYPOINT ["/demo-collector", "--config", "/config.yaml"]
