# The Go server: one program in an otherwise empty image.
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /server ./cmd/server

FROM build AS build-demo
RUN CGO_ENABLED=0 go build -trimpath -o /devserver ./cmd/devserver

FROM scratch AS server
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /server /server
USER 65532:65532
ENV LISTEN_ADDR=0.0.0.0:8081
ENTRYPOINT ["/server"]

# Same server with an invented SEC. Used only by compose.demo.yaml.
FROM server AS demo
COPY --from=build-demo /devserver /devserver
ENTRYPOINT ["/devserver"]

# Last, so a plain `docker build` never produces the demo.
FROM server
