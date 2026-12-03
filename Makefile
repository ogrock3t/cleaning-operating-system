.PHONY: generate generate-openapi generate-sqlc test

generate: generate-openapi generate-sqlc

generate-openapi:
	go run github.com/oapi-codegen/oapi-codegen/v2/cmd/oapi-codegen@v2.8.2 -config contracts/oapi-codegen.yaml contracts/openapi.yaml

generate-sqlc:
	go run github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1 generate

test:
	go test ./...
