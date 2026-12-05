FROM node:24-alpine AS frontend
WORKDIR /src/frontend
COPY frontend/package.json frontend/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY frontend/src ./src
RUN npm run build

FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/cleanops ./cmd/service

FROM alpine:3.23
WORKDIR /app
COPY --from=build /out/cleanops /usr/local/bin/cleanops
COPY --from=frontend /src/frontend/dist/ ./frontend/dist/
USER 65532:65532
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/cleanops"]
