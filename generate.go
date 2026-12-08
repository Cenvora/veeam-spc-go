package veeamspc

// Regenerate the client from the pinned spec (needs only Go; the oapi-codegen
// version is pinned in go.mod). To rebuild the OpenAPI 3 spec from the
// published Swagger 2.0 file as well, run `make spec` (needs node and python).
//go:generate go tool oapi-codegen -config oapi-codegen.yaml spec/vspc_rest_3_7.oas3.json
