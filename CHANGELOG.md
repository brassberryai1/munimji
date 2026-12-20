# Changelog

## v2.0.0 - 2026-12-20

### Phase 0 - Data Accuracy & Official TallyPrime XML Alignment
- Fixed missing Sales/Purchase ledger lines in `reply.go` by parsing nested `<ACCOUNTINGALLOCATIONS.LIST>` inside `<INVENTORYENTRIES.LIST>` / `<ALLINVENTORYENTRIES.LIST>` (and `<INVENTORYALLOCATIONS.LIST>` inside ledger entries) without double-counting, matching TallyPrime's official `sample-xml.pdf` specification.
- Derived voucher totals cleanly in order: top-level `<AMOUNT>` outside sublists (`voucher`) -> ledger line matching `PARTYLEDGERNAME` (`party_ledger`) -> max(Dr, Cr) (`lines`) -> fallback (`guess`).
- Added explicit `ISDEEMEDPOSITIVE` `"yes"`/`"no"` direction handling in `reply.go` and stripped negative debit sign on inventory item amounts (`itemLinesOf`) so Purchase items show positive amounts.
- Added `ISCANCELLED`, `ISOPTIONAL`, and `ISDELETED` parsing and excluded those vouchers from `dash.go` totals and `fullcheck.go` mismatch alerts; upgraded `fullcheck.go` balancing fallback to distinguish Purchase vs Sales sides.
- Switched voucher detail amounts, items, and ledger lines in `index.html` to existing `inrPaise()` (2 decimals), used `Math.abs()` on item totals, and updated mismatch warning copy so parser gaps do not falsely blame Tally.
- Added 5 golden XML fixtures in `testdata/` plus `reply_accounting_test.go`.

### Phase 1 - Repo Cleanup, Security & CI
- Removed nested 5.9 MB `Munshiji-1.149-source-*.zip`.
- Consolidated root web files as single source of truth synced into `phone/` and `pages/` (including `cover.jpg`, `splash-fill.png`, `splash-track.png`) and added `scripts/sync_web.py`.
- Added `.jpg`/`.jpeg` content type support to `phoneweb.go`.
- Unified versions to `2.0.0` across `VERSION`, `build.go`, `index.html`, `sw.js`, and READMEs.
- Replaced `Access-Control-Allow-Origin: *` in `server.go` and `phonesync.go` with `setAllowedCORS` allowlisting localhost, private LAN subnets, `*.github.io`, `*.web.app`, and `*.firebaseapp.com`.
- Added `.gitignore`, Go-first `.github/workflows/release.yml` (read-only + `-tags write` + `-tags console` Windows EXEs), and updated `AGENTS.md`, `CLAUDE.md`, `THINGS_TO_REMEMBER.md`, and `MASTER_PROMPT.md` to match Go.

### Phase 2 - Multi-Year History & Exact Money Math
- Raised `monthsBetween` cap from `36` to `240` months, made `dayCapDays` configurable (`MUNSHI_MAX_DAYS`, default `1825` days / 5 years up to `7300`), raised `DAY_COUNTS` cap to `2000`, and replaced silent `20000` truncation in `main.go` with `200000` + explicit `logSync` warning.
- Added 15-day rolling lookback (`MUNSHI_LOOKBACK_DAYS`) in `incremental.go` and upgraded `dedupVouchers` / `changeKey` to prefer `GUID`, falling back to `voucherType|date|number|party` (omitting `amount`).
- Added `paise.go` (`int64` paise arithmetic, GST basis-point split parity, tolerance balance check) + `paise_test.go`.
- Added `fy_shard.go` (per-Indian-FY gzipped JSON shards + `/api/fy-shards`).

### Phase 3 - Business Types, 21 UDFs, TDL Scanner & Write Safety
- Added `config/business_types_config.json` (12 Constitutions, 9 GST Categories, 20 Nov 2026 REG-01 Activity Tags, 31 Industry Profiles + Hybrid union mode) and `business_profile.go` (`//go:embed`, `/api/business-types`, `/api/business-profile`).
- Added `tdl_scanner.go` (UTF-8/UTF-16/Win-1252 `.tdl`/`.txt` scanner, `[System: UDF]` extraction, conflict check, read-only `sync_udf_export.tdl` generator, `/api/tdl/registry`, `/api/tdl/scan`).
- Expanded `voucherfields.go` and `reply.go` to capture all 21 Spice House UDFs verbatim (including legacy spellings `despatchtDestName` and `EnableDespatchtDest`) and removed duplicate `LRNO` entry.
- Added `REMOTEID` attribute + `<GUID>`/`<REMOTEID>` + `<PERSISTEDVIEW>`/`<ISINVOICE>` tags, explicit response counter labels (`ERRORS:`, `IGNORED:`, etc.), and raw outgoing XML audit logging (`private/xml_audit/YYYY-MM-DD/`) in `write.go`.

### Phase 4 - Cloud Templates, GSTR-1, Trading/P&L, BRS, Print & OCR
- Added `config/firestore.rules.template`, `config/storage.rules.template`, `config/firebase.json.template`, and `docs/CLOUD_LANE_DECISION.md`.
- Added `docs/TALLY_XML_REFERENCE_SUMMARY.md` distilled from TallyPrime's official `sample-xml.pdf`.
- Added pure-Go `gstr1.go` (`/api/gstr1`), `pnl_trading.go` (`/api/reports/pnl`), `brs.go` (`/api/brs/reconcile` with closing-balance mismatch check & SHA-256 dedup), `print_formats.go` (`/print/a5`, `/print/thermal`), and `ocr_sidecar.go` (`/api/ocr/status` for optional local Tesseract CLI).
