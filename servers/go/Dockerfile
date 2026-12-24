# Build from the repository root: docker build -f servers/go/Dockerfile -t mpbench-go-server .
FROM golang:1.27 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY protocol ./protocol
COPY servers/go ./servers/go
RUN CGO_ENABLED=0 go build -trimpath -o /out/server ./servers/go/cmd/server

FROM gcr.io/distroless/static-debian12
COPY --from=build /out/server /server
ENTRYPOINT ["/server"]
