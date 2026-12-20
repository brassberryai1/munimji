# Changelog — MunimJi

## [2.1.0] - 2026-12-20
### Added
- Dark-navy & metallic gold fintech UI (`#071022` / `#E5BA4E`) with custom **Munimजी** branding, 3D circular emblem (`adaptive-icon-1024.png` with safe-zone padding), and antique wooden accounting box mascot (`splash-mascot.svg`).
- 11 new v2.1 API endpoints implemented in both Go (`go_agent/`) and Python (`pc_agent/`):
  1. `GET /api/v2/business-profiles`
  2. `POST /api/v2/business-profiles/apply`
  3. `POST /api/v2/tdl/scan`
  4. `GET /api/v2/tdl/registry`
  5. `GET /api/v2/reports/gstr1`
  6. `GET /api/v2/reports/pnl-trading`
  7. `GET /api/v2/reports/trial-balance`
  8. `POST /api/v2/brs/reconcile`
  9. `GET /api/v2/shards`
  10. `POST /api/v2/shards/archive`
  11. `POST /api/v2/staging/confirm`
- Dual printing engine using ReportLab (A4, A5, and 80mm thermal PDFs + ESC/POS text receipt) with Spice House UDFs (`itemmarka`, `ShWeightLess`, `ShWeightLessT`, `TDLFREIGHT`, `despatchthroughName`, `despatchtDestName`, `BasicFinalDestination`, `EIBuyercityname`, `OTSCustomizedFormat`).
- Firebase Spark free-tier `firestore.rules`, `storage.rules`, `firestore.indexes.json`, and GitHub Actions CI/CD workflow.

## [2.0.0] - Foundation (Included)
- Exact `int64` paise arithmetic (eliminating floating-point rounding drift).
- Multi-step TallyPrime XML amount extraction hierarchy (handles nested `ACCOUNTINGALLOCATIONS.LIST`, `ALLINVENTORYENTRIES.LIST`, `BANKALLOCATIONS.LIST`, and `BILLALLOCATIONS.LIST`).
- Per-Financial-Year SQLite data sharding (`data/shards/FYxxxx-xx.db` in WAL mode) + gzipped SHA-256 archival snapshots.
- Multi-business profile engine (`config/business_types_config.json`) with **31 industry presets** and **hybrid activity modes**.
- Strict two-phase PC confirm gate (`MOBILE_DRAFT` -> `PC_PENDING` -> `OWNER_APPROVED` -> `TALLY_IMPORTED` / `TALLY_ERROR`).
