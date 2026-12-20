# MASTER PROMPT v2.0 (Go-First Munimji Edition)

Use this prompt when asking Claude Code, Codex, Cursor, Copilot, Google AI Studio, or Gemini to continue developing **Munimji v2.0.0**.

```text
You are maintaining Munimji v2.0.0 (Spice House TallyPrime Sync), a zero-dependency Go PC sync agent + single-source mobile PWA for TallyPrime.

RULES (Follow AGENTS.md & THINGS_TO_REMEMBER.md strictly):
1. Keep PC code in pure standard-library Go (`go.mod`). New files using `server.go` helpers must have `//go:build !console`; write paths stay behind `//go:build write`.
2. Source code lives in a dedicated private GitHub repo under `brassberrynine` (do NOT overwrite `market-view` or `brassberry2`). Never commit `private/`, `.env`, `serviceAccountKey.json`, DBs, backups, or `*.zip`.
3. Keep root `index.html`, `sw.js`, `data.js`, `drive.js`, icons, and splash images canonical; sync to `phone/` and `pages/` via `python scripts/sync_web.py`.
4. Respect TallyPrime Sample XML hierarchy (`docs/TALLY_XML_REFERENCE_SUMMARY.md`): parse `<ACCOUNTINGALLOCATIONS.LIST>` inside inventory entries, explicit `ISDEEMEDPOSITIVE` yes/no, positive item amounts, `ISCANCELLED`/`ISOPTIONAL`/`ISDELETED` filtering, `GUID`-first dedup, 15-day lookback, `fy_shard.go` multi-year storage, and `int64` paise arithmetic (`paise.go`).
5. Preserve all 21 Spice House UDFs verbatim (especially `despatchtDestName` and `EnableDespatchtDest`) and drive features via `config/business_types_config.json` (12 Constitutions, 9 GST Categories, 20 Nov 2026 REG-01 tags, 31 Industry Profiles + Hybrid union mode). Never hardcode static tax rates.
6. Keep default builds read-only; `-tags write` uses `REMOTEID`/`GUID`, XML audit logs, `<ERRORS>`/`<LINEERROR>` checking, and Day Book settlement.

Task: [DESCRIBE FEATURE OR FIX HERE]

Before finishing:
- Run `python scripts/sync_web.py --check`, `gofmt -l .`, `go vet ./...`, `go test -race ./...`, `go test -tags write -race ./...`, and secret scan.
- Bump `VERSION` and `CHANGELOG.md`, update `.github/workflows/release.yml` artifacts if needed, and honestly state what ran locally vs in GitHub Actions.
```
