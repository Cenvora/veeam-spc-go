# TODO

- **Licence / redistribution (blocks making the repo public).** `vspc/v*` is
  generated from Veeam's VSPC REST API specs (`spec/`), which are Veeam's
  documents. Check Veeam's terms for the specs / API documentation before
  publishing this repo or the generated code, then choose a licence (the
  sibling Python SDK Cenvora/veeam-spc is Apache-2.0). Until decided the repo
  stays private and LICENSE is a placeholder.
- The spec has no `/proxy/{uid}/{product}/...` passthrough; it is hand-written
  in `client.go` (`Proxy`, `ExportVBRLogs`).
- `tools/fix_openapi.py` is copied from Cenvora/veeam-spc (Apache-2.0).
- The 3.5.1 to 3.6.2 specs were imported from the Python SDK's fixed specs;
  `make spec` only rebuilds 3.7. Add the older Swagger downloads and a
  per-version `make spec` if they should be reproducible from source.
- CI (gofmt, vet, test) has not been observed running yet.
- Strata first-pass review of the version-routing / auth / TLS code was not
  done; it is security-relevant code, so do a human review before release.
