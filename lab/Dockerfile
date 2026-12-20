FROM golang:1.25-alpine AS build
WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 go build -trimpath -o /gridlab .
FROM scratch
COPY --from=build /gridlab /gridlab
USER 65532:65532
ENTRYPOINT ["/gridlab"]
