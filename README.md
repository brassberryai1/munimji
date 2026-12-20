# MunimJi v2.1.0 — Smart TallyPrime Sync & Mobile Accounting

Dark-gold, fault-tolerant PC-to-mobile TallyPrime accounting bridge built for **Spice House** (and 30 other industry presets + hybrid modes).

## What Is Included
- **`go_agent/`** — Standalone Go 1.26/1.27 backend implementing all **11 new v2.1 API endpoints**, exact `int64` paise math, multi-step XML extraction, FY archival shards, GSTR-1, P&L/Trading/BS, BRS, TDL scanner, and two-phase staging gate (zero external Go dependencies).
- **`pc_agent/`** — Python 3.12+ (FastAPI `0.168.3` / stdlib fallback) sync engine, dynamic TDL/UDF scanner, SQLite WAL per-FY shards, local PDF/CSV OCR scanner (`pdfplumber`), ReportLab A4/A5/80mm thermal PDF invoice printer, and automated self-check suite.
- **`mobile_app/`** — React + TypeScript + Vite `8.4.4` + Tailwind CSS v4 + Capacitor `9.2.0` + Firebase JS SDK `13.5.1` dark-gold fintech PWA featuring Munimजी branding and antique wooden accounting box mascot.
- **`config/`** — `business_types_config.json` (31 presets + hybrid modes) and `udf_registry.json` (all 21 exact Spice House UDFs).
- **`tdl_helpers/`** — Read-only `sync_udf_export.tdl` helper collection.
- **`firebase/`** — Spark free-tier hardened `firestore.rules`, `storage.rules`, `firestore.indexes.json`, `firebase.json`.
- **`assets/`** — `munimji-emblem.svg`, `munimji-emblem-512.png`, `adaptive-icon-1024.png` (Android safe-zone padded), `splash-mascot.svg`.
- **`.github/workflows/release.yml`** — Automated CI/CD pipeline building `MunimJi-2.1.0.exe` (Go), `MunimJiAgent-2.1.0.exe` (PyInstaller `6.22.3`), PWA `dist/`, optional Capacitor `.apk`, and checksummed release `.zip`.

## Quick Start
1. **Verify Python & run self-checks:** `python pc_agent/tests/run_self_checks.py`
2. **Run Python PC Agent locally:** `python -m munimji.main --serve --port 8787` (with `PYTHONPATH=pc_agent/src`)
3. **Compile & run Go backend (Windows PC):** `cd go_agent && go test -race ./... && go build -o bin/MunimJi-2.1.0.exe ./cmd/munimji`
4. **Build Mobile PWA (for Samsung Galaxy S26 / Capacitor Android):** `cd mobile_app && npm install && npm run build`
5. **TallyPrime Setup:** In TallyPrime, open **F1 (Help) -> Settings -> Advanced Configuration**, enable **HTTP Server** on port `9000`.
6. **GitHub Auto-Release:** Push this repo to your private GitHub repo (e.g., `brassberrynine/munimji`) — GitHub Actions builds the Windows `.exe` binaries, PWA, and `.zip` automatically.
