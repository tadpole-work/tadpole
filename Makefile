.PHONY: lint test

lint:
	go vet ./...
	test -z "$$(gofmt -l cmd internal pkg seeds tools)"
	go run ./tools/nocomments
	cd web && pnpm -s lint

test:
	go test -race ./...
