FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY api ./api
COPY worker ./worker
COPY internal ./internal
ARG APP_VERSION=dev
RUN CGO_ENABLED=0 go build -ldflags="-X main.version=${APP_VERSION}" -o /out/api ./api && \
    CGO_ENABLED=0 go build -ldflags="-X main.version=${APP_VERSION}" -o /out/worker ./worker
FROM alpine:3.22 AS api
COPY --from=build /out/api /usr/local/bin/api
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/api"]

FROM alpine:3.22 AS worker
COPY --from=build /out/worker /usr/local/bin/worker
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/worker"]
