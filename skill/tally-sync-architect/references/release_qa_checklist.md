# Self-Checking QA Loop, Security, and Release Packaging Checklist

Run this entire checklist after EVERY code edit or feature addition. Do not skip steps and do not mark a task complete while any check fails.

## Phase 1: Static Analysis and Linting

**Python PC Agent (default):**

- `ruff check .` (or `flake8`) -> 0 errors
- `mypy src/` (or strict type check on core accounting/sync modules) -> 0 errors
- Verify `requirements.txt` / `pyproject.toml` pins versions and uses only free/open-source packages

**Go PC Agent (if Go build selected):**

- `go vet ./...` -> 0 errors
- `gofmt -l .` -> clean (no unformatted files)
- `go test -race ./...` -> 100% pass

**Mobile PWA / Frontend:**

- `npm run lint` -> 0 errors
- `npx tsc --noEmit` -> 0 errors
- `npm run build` -> clean production bundle in `dist/`

## Phase 2: Automated Test Suite (Self-Check Invariants)

1. **Accounting math invariants:** Debit total == Credit total on every generated voucher and Trial Balance; Assets == Liabilities + Equity on Balance Sheet; GST rounding within 0.01 tolerance; CGST + SGST == IGST parity check.
2. **Business Type preset & Hybrid mode tests:**
   - Validate `config/business_types_config.json` JSON schema (unique profile IDs, valid groups, valid GST categories & Nov 2026 REG-01 tags).
   - Verify `trading_wholesale_spices` enables all 21 Spice House UDFs, `services_general` hides stock inventory by default, `composition` switches invoice title to `Bill of Supply` and disables ITC/GSTR-1, `rental_immovable_property` enables Rent Roll & TDS 194I, `trust_ngo_society_club` enables 80G Receipts & Income/Expenditure, and `custom_hybrid_multi_business` cleanly unions 2+ selected profiles without losing historical vouchers on profile switch.
3. **Tally XML mock round-trip:**
   - Parse sample HTTP 200 success AND HTTP 200 failure (`<ERRORS>1</ERRORS>`, `<LINEERROR>Ledger not found</LINEERROR>`) responses.
   - Confirm failure never flips voucher status to `synced_to_tally`.
   - Confirm idempotency (`REMOTEID` / `clientTxId` prevents duplicate imports on retry).
4. **Full historical chunking test:** Simulate 3+ years of vouchers across financial year boundaries (Apr 1 - Mar 31); verify resume from interrupted checkpoint leaves 0 gaps and 0 duplicates.
5. **TDL/UDF parser & preservation test:** Run scanner against test fixtures containing all 21 Spice House UDFs from `Dalali.txt`, `kamdar1.txt`, `spicehouse.txt`, `ledgercity.txt`, `closingbalance.txt`, and `New Invoice Plus.txt`; assert exact spelling of `despatchtDestName` and `EnableDespatchtDest` and confirm UDFs survive export -> mobile edit -> import round-trip.
6. **OCR & Bank parser fixture test:** Confirm purchase bill parser computes tax breakup correctly and bank statement parser catches a deliberate 1.00 closing-balance mismatch.
7. **Print template smoke test:** Render sample Sales Invoice PDF, Service/Bill of Supply PDF, and Ledger Statement PDF; assert valid non-empty PDF, page count >= 1, GSTIN/HSN/SAC/UDF fields present where enabled.
8. **Firebase rule & quota sanity check:** Verify no `allow read, write: if true` rule exists, confirm reports read from summary snapshots instead of scanning full voucher collections, and verify zero hardcoded secrets exist in the repo (`git diff` + regex scan for API keys, private keys, `serviceAccount`).

## Phase 3: Error Auto-Fix Loop

If ANY check in Phase 1 or Phase 2 fails:

1. Capture the exact error message and failing file/line.
2. Fix the root cause (never silence errors with bare `except: pass`, skipped tests, or disabled linters).
3. Re-run the failing check AND dependent regression checks.
4. Repeat until 0 errors remain.

## Phase 4: GitHub Commit, Version Tag, and Release Packaging

On every completed edit:

1. Bump semantic version (`VERSION` file, `package.json`, `pyproject.toml`/`main.go`) and prepend entry to `CHANGELOG.md`.
2. Verify `.gitignore` excludes `.env`, `serviceAccountKey.json`, `*.db`, `*.sqlite`, `logs/`, `backups/`, `node_modules/`, `__pycache__/`, `dist/`, `build/`.
3. Commit with a descriptive conventional commit (`feat:`, `fix:`, `refactor:`, `chore:`) and push to the configured private GitHub repo under `brassberrynine` (never force-push `main`).
4. Build / assemble all 4 deliverables (bundling BOTH `udf_registry.json` AND `business_types_config.json`):
   - `source/` (clean source tree excluding secrets and build caches)
   - `pc_exe/` (Windows `.exe` via PyInstaller `--onefile` or `GOOS=windows GOARCH=amd64 go build`, with `udf_registry.json`, `business_types_config.json`, templates, and `tdl_helpers/` bundled; verify startup `--version` / `/health`)
   - `mobile_app/` (production PWA `dist/` bundle + Capacitor Android `.apk` debug/release build when Android SDK/Gradle is available)
   - `tdl_helpers/` (`sync_udf_export.tdl` + `udf_registry.json`)
5. Package into a single versioned archive: `TallySync_vX.Y.Z_YYYYMMDD.zip` containing `source/`, `pc_exe/`, `mobile_app/`, `tdl_helpers/`, `docs/`, `CHANGELOG.md`, and `SHA256SUMS.txt`.
6. Test archive integrity (`python -m zipfile -t` or `unzip -t`) before delivering.

## Honest Reporting Template (Include at End of Every Release)

List concisely:

- Version & GitHub commit/branch status (pushed vs ready-to-push because no token)
- Checks run and pass/fail counts (lint, types, tests, smoke test)
- Artifacts actually built locally vs built via GitHub Actions workflow (never pretend a `.exe` or `.apk` was compiled if the sandbox lacks the SDK)
- Firebase rules/indexes or schema migration steps the user needs to deploy (if changed)
- Exact `.zip` filename and SHA-256 checksum
