# TODO

- The spec has no `/proxy/{uid}/{product}/...` passthrough; it is hand-written
  in `client.go` (`Proxy`, `ExportVBRLogs`).
- `tools/fix_openapi.py` is copied from Cenvora/veeam-spc (Apache-2.0).
- The 3.5.1 to 3.6.2 specs were imported from already-fixed copies of Veeam's specs;
  the original Swagger downloads are not kept.
- Strata first-pass review of auth/TLS/routing done; fixed redirects, expires_in and proxy "..". A human review is still advisable before release.
