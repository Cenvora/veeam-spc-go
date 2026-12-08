.PHONY: generate add-version test check
# Regenerate the Go client from the committed OAS3 spec.
generate:
	go generate ./...

# Add an API version: make add-version API=3.8 SERVER=9.4 SPEC=path/to/spec.json
add-version:
	go run ./tools/gen add -api $(API) -server $(SERVER) -spec $(SPEC)

test:
	go build ./... && go vet ./... && go test ./...

check: test
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)
