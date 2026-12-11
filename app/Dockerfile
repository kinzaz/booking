FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY worker ./worker
COPY outbox_publisher ./outbox_publisher
COPY confirmation_consumer ./confirmation_consumer
COPY crash_lab ./crash_lab
COPY internal ./internal
ARG APP_VERSION=dev
RUN CGO_ENABLED=0 go build -ldflags="-X main.version=${APP_VERSION}" -o /out/api ./api && \
    CGO_ENABLED=0 go build -ldflags="-X main.version=${APP_VERSION}" -o /out/worker ./worker && \
    CGO_ENABLED=0 go build -o /out/outbox-publisher ./outbox_publisher && \
    CGO_ENABLED=0 go build -o /out/confirmation-consumer ./confirmation_consumer && \
    CGO_ENABLED=0 go build -o /out/crash-lab ./crash_lab
FROM alpine:3.22 AS api
COPY --from=build /out/api /usr/local/bin/api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]

FROM alpine:3.22 AS worker
COPY --from=build /out/worker /usr/local/bin/worker
COPY --from=build /out/outbox-publisher /usr/local/bin/outbox-publisher
COPY --from=build /out/confirmation-consumer /usr/local/bin/confirmation-consumer
COPY --from=build /out/crash-lab /usr/local/bin/crash-lab
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/worker"]
