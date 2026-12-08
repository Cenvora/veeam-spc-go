# TODO

- **Licence / redistribution (blocks making the repo public).** `vspc/api` is
  generated from Veeam's VSPC REST API spec (`spec/`), which is Veeam's
  document. Check Veeam's terms for the spec / API documentation before
  publishing this repo or the generated code, then choose a licence (the
  sibling Python SDK Cenvora/veeam-spc is Apache-2.0). Until decided the repo
  stays private and LICENSE is a placeholder.
- The spec has no `/proxy/{uid}/{product}/...` passthrough; it is hand-written
  in `client.go` (`Proxy`, `ExportVBRLogs`).
- `tools/fix_openapi.py` is copied from Cenvora/veeam-spc (Apache-2.0).
