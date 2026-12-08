SPEC_VER ?= 3_7
SWAGGER  := spec/vspc_rest_$(SPEC_VER).swagger.json
OAS3     := spec/vspc_rest_$(SPEC_VER).oas3.json
TMP      := spec/.tmp_oas3.json

.PHONY: generate spec test check
# Regenerate the Go client from the committed OAS3 spec.
generate:
	go generate ./...

# Rebuild the OAS3 spec from the Swagger 2.0 file Veeam published (node + python).
spec:
	npx -y swagger2openapi@7 --patch --warnOnly --outfile $(TMP) $(SWAGGER)
	python tools/fix_openapi.py $(TMP) $(OAS3)
	python -c "import os; os.remove('$(TMP)')"

test:
	go build ./... && go vet ./... && go test ./...

check: test
	@test -z "$$(gofmt -l .)" || (gofmt -l .; exit 1)
