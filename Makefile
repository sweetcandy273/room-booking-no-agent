.PHONY: build test test-integration lint fmt check run

TEST_PG_DSN ?= host=127.0.0.1 port=5432 user=booking dbname=booking_test sslmode=disable TimeZone=UTC
TEST_MYSQL_DSN ?=

build:
	go build ./...

test:
	go test -race -count=1 ./...

# Needs TEST_PG_DSN and/or TEST_MYSQL_DSN pointing at throwaway databases.
test-integration:
	TEST_PG_DSN="$(TEST_PG_DSN)" TEST_MYSQL_DSN="$(TEST_MYSQL_DSN)" go test -race -count=1 -tags=integration ./internal/adapter/repository/gormrepo/

fmt:
	gofmt -l -w .

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	go vet -tags=integration ./...
	golangci-lint run ./...

check: build lint test test-integration

run:
	DB_AUTO_MIGRATE=true go run ./cmd/api
