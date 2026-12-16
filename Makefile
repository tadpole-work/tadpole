.PHONY: lint test cities

lint:
	go vet ./...
	test -z "$$(gofmt -l cmd internal pkg seeds tools)"
	go run ./tools/nocomments
	go run ./tools/passthrough
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0 run ./...

test:
	go test -race ./...

cities:
	go run ./tools/gencities
