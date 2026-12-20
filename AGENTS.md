# AGENTS.md - Persistent Instructions (Munimji v2.0.0 Go-First)

Read `THINGS_TO_REMEMBER.md`, `config/business_types_config.json`, `config/udf_registry_seed.json`, and `docs/TALLY_XML_REFERENCE_SUMMARY.md` before editing code.

- **Stack:** Standard-library Go PC agent (`!console` GUI server, `-tags console` CLI, `-tags write` write-enabled build) + vanilla PWA (`index.html` canonical -> synced to `phone/` & `pages/` via `scripts/sync_web.py`).
- **Critical Build Tag Rule:** Any new `.go` file calling `server.go` helpers (`writeJSON`, `privateDir`, `loadVouchers`) MUST start with `//go:build !console`.
- **Tally XML Safety:** Parse nested `<ACCOUNTINGALLOCATIONS.LIST>`, handle `ISDEEMEDPOSITIVE` yes/no explicitly, filter `ISCANCELLED`/`ISOPTIONAL`/`ISDELETED`, key dedup on `GUID`, log outgoing XML, send `REMOTEID`/`GUID`, and parse `<ERRORS>`/`<LINEERROR>` even on HTTP 200.
- **Exact UDFs & Business Types:** Preserve all 21 Spice House UDFs verbatim (incl. `despatchtDestName` & `EnableDespatchtDest`) and keep `trading_wholesale_spices` as default preset in `business_types_config.json`.
- **Verify Every Edit:** Run `scripts/sync_web.py --check`, `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `go test -tags write -race ./...`, and secret scan. Never fake test or EXE results.
