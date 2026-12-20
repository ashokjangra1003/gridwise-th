FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY *.go ./
RUN go mod tidy && CGO_ENABLED=0 go test ./... && CGO_ENABLED=0 go build -trimpath -o /gridv4 .
FROM scratch
COPY --from=build /gridv4 /gridv4
USER 65532:65532
ENTRYPOINT ["/gridv4"]
