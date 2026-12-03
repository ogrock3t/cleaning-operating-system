FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/cleanops ./cmd/service

FROM alpine:3.23
COPY --from=build /out/cleanops /usr/local/bin/cleanops
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/cleanops"]
