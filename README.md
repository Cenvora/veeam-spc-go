<h1 align="center">
<br>
<img src="media/Veeam_logo_2024_RGB_main_20.png" alt="Veeam Logo" height="100">
<br>
<br>
Veeam Service Provider Console Go API Client
</h1>

> [!IMPORTANT]
> **This repository is archived.** The Go client now lives in [Cenvora/veeam-spc](https://github.com/Cenvora/veeam-spc) as the module `github.com/Cenvora/veeam-spc/go/vspc`, a wrapper over a shared Rust core that also covers VSPC 9.4 (API 3.8).

<h4 align="center">
Go module for interacting with the Veeam Service Provider Console REST API
</h4>

<!-- Summary -->
This project is an independent, open source Go client for the Veeam Service Provider Console <a href="https://helpcenter.veeam.com/docs/vac/rest/reference/vspc-rest.html">REST API</a>. It is not affiliated with, endorsed by, or sponsored by Veeam Software.
<!-- Summary -->

> **Beta.** The hand-written client API may still change before v1.0.

## Install

    go get github.com/Cenvora/veeam-spc-go@latest

Requires Go 1.26+. Releases are git tags; docs on
[pkg.go.dev](https://pkg.go.dev/github.com/Cenvora/veeam-spc-go).

## Supported versions

VSPC serves every version under `/api/v3`; the version is declared in the
`X-Client-Version` header, which the client sends for you. Each console
release maps to one API version and one generated package.

| VSPC version | API version | Package | Supported |
|---|---|---|---|
| 9.3 | 3.7 | `vspc/v3_7` | ✅ |
| 9.2 | 3.6.2 | `vspc/v3_6_2` | ✅ |
| 9.1 | 3.6.1 | `vspc/v3_6_1` | ✅ |
| 9 | 3.6 | `vspc/v3_6` | ✅ |
| 8.1 | 3.5.1 | `vspc/v3_5_1` | ✅ |
| < 8.1 | < 3.5.1 | | ❌ (`ErrUnsupportedServer`) |

A newer console maps to the newest known API.

## Usage

```go
package main

import (
    "context"
    "log"
    "time"

    veeamspc "github.com/Cenvora/veeam-spc-go"
    _ "github.com/Cenvora/veeam-spc-go/vspc/all" // link in the API versions
)

func main() {
    ctx := context.Background()

    // API key, or OAuth2 password grant (token refresh handled for you):
    c, err := veeamspc.New("https://vspc.example.test:1280", apiKey,
        veeamspc.WithTimeout(20*time.Second))
    // c, err := veeamspc.NewWithPassword(url, user, pass)
    if err != nil {
        log.Fatal(err)
    }
    defer c.Close()

    // Pick the API version from the console (do this once and store it)...
    apiVer, serverVer, err := c.Detect(ctx)
    // ...or choose it: veeamspc.New(url, key, veeamspc.WithAPIVersion("3.6.2"))

    // Call any operation by its operationId. The client routes it to the
    // package for the selected version and sets X-Client-Version:
    res, err := c.Call(ctx, "GetCompanies", veeamspc.Params{"limit": 100})
    companies := res.Data // decoded JSON; or res.Decode(&yourStruct)
    res, err = c.Call(ctx, "GetCompany", companyUID, nil)

    // Version-agnostic helpers:
    about, err := c.About(ctx)
    agents, err := c.ManagementAgents(ctx, 100, 0)

    // VBR 13 through a management agent (POST /proxy/{uid}/vbr/api/v1/exportlogs):
    resp, err := c.ExportVBRLogs(ctx, agentUID, "1.3-rev1", strings.NewReader(body))
}
```

Error handling is elided above. `Call` takes the operation's arguments after
`ctx` in order (path parameters, then `Params` or `nil`, then a request body
where there is one) and converts them to the selected version, so a parameter
that version lacks is an error. Like Python imports, Go links packages at build
time: `vspc/all` includes every version (large); import single versions such
as `_ ".../vspc/v3_7"` to keep the binary small.

## Typed API

For compile-time types, use one version's generated client. It shares the
connection and credentials, and `v3_7.New` always uses API 3.7:

```go
t, err := v3_7.New(c)
r, err := t.GetCompaniesWithResponse(ctx, &v3_7.GetCompaniesParams{})
```

Or select by the client's version: `veeamspc.Typed[*v3_6_2.ClientWithResponses](c)`
(an error names the package to import if it is not linked in).

Errors: non-2xx statuses are `*veeamspc.Error` (`StatusCode`, `Message`,
`IsUnauthorized()`, ...); network failures are `*veeamspc.TransportError`
(`IsTimeout()`). `Call` returns non-2xx statuses as `*veeamspc.Error`; methods on the
generated typed clients return the raw response, so check its status yourself.

## TLS and security

TLS is verified by default. For a console with a self-signed certificate, in
order of preference:

- `WithRootCAs(pem)`: trust that certificate or your private CA (host name checks still apply).
- `WithPinnedCertSHA256(fingerprint)`: accept only the leaf with that SHA-256 fingerprint.
- `WithInsecureSkipVerify()`: no verification; exposes credentials to anyone who can intercept.

These configure the one shared transport (typed clients and the proxy included)
and cannot be combined with `WithHTTPClient`.

Credentials are sent only in the `Authorization` header (or the token request
body) and are never put in a URL, error or log; `Client` prints `[REDACTED]` for
`%v`, `%#v` and `slog`. Redirects are never followed. `WithTimeout` bounds dial,
TLS and response headers, not the whole transfer, so log downloads are not cut
off; use the context for a total deadline.

## Adding an API version

Everything version-specific is generated from `spec/versions.json` and the
pinned specs in `spec/` (the generated `vspc/v*` packages are not edited by
hand). Only Go is needed to regenerate:

    go generate ./...

To add a version:

    go run ./tools/gen add -api 3.8 -server 9.4 -spec path/to/vspc_rest_3_8.json

`-spec` is an OpenAPI 3 file or Veeam's Swagger 2.0 download (converted with
node `swagger2openapi` and `tools/fix_openapi.py`; needs node and python). The
command stores the spec, registers the version and regenerates. If oapi-codegen
reports duplicate type names, run `python tools/fix_dupes.py <spec> <TypeName>...`
and regenerate. Then `make check` and commit.

The VSPC spec has no log/case API and no proxy passthrough; those are
hand-written in `client.go`.

## Development

`make check` runs build, vet, tests and gofmt; CI does the same. Tests use
`httptest` only: no credentials or real hostnames in this repo.
