MUNIMJI 2.0.0

Munimji syncs your TallyPrime books to this PC and your mobile phone (PWA).

TWO PC BUILD MODES (Clear Difference)
- Munshi.exe (default build, NO `-tags write`): Strictly READ-ONLY. It cannot create, edit, or delete vouchers in TallyPrime.
- Munshi-write.exe (built with `-tags write`): Enables Receipt and Payment voucher writing ONLY, gated behind Settings switches, Rs 1 Day Book test, REMOTEID/GUID idempotency, XML audit logging (private/xml_audit/), and Day Book settlement. Always back up your Tally company before turning writing on.

WHAT'S NEW IN 2.0.0
- Fixed nested ACCOUNTINGALLOCATIONS.LIST parsing (Sales/Purchase taxable ledger lines on item invoices) and negative Purchase item display.
- Accurate voucher totals (top-level XML -> party ledger line -> balanced Dr/Cr), paise shown on voucher lines, and accurate sync mismatch warnings.
- Cancelled/Optional/Deleted vouchers excluded from totals.
- Multi-year FY shards (/api/fy-shards), 15-day rolling lookback, and GUID-first dedup.
- Business Types engine (31 profiles + Hybrid mode via /api/business-profile, default Spice House).
- Dynamic TDL/UDF scanner (/api/tdl/scan) preserving all 21 Spice House UDFs verbatim.
- Built-in Go GSTR-1 (/api/gstr1), Trading/P&L (/api/reports/pnl), CSV Bank Recon (/api/brs/reconcile), A5/80mm thermal print (/print/a5, /print/thermal), and local Tesseract OCR status (/api/ocr/status).

TO BUILD FROM SOURCE (Windows 64-bit)
1. Install Go matching go.mod from https://go.dev/dl/
2. Read-only EXE: go build -ldflags "-H=windowsgui" -o Munshi.exe .
3. Write-enabled EXE: go build -tags write -ldflags "-H=windowsgui" -o Munshi-write.exe .
4. Or push to GitHub and let .github/workflows/release.yml run tests and compile all EXEs automatically.
