FROM golang:1.26.12-alpine3.24 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go test -tags=apu_edge_lab -c -o /out/probe ./cmd/apu-verify

FROM alpine:3.24
COPY --from=build /out/probe /usr/local/bin/probe
USER 10001:10001
ENTRYPOINT ["/usr/local/bin/probe","-test.v","-test.timeout=100s"]
