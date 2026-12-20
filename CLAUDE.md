# CLAUDE.md

@THINGS_TO_REMEMBER.md
@AGENTS.md

Before changing code:
1. Check `VERSION`, `CHANGELOG.md`, `config/business_types_config.json`, and `config/udf_registry_seed.json`.
2. Preserve Go zero-dependency standard-library architecture (`//go:build !console` for server files, `//go:build write` for write paths).
3. Keep `testdata/*.xml` golden fixtures passing, and report honestly which checks actually ran in this environment vs GitHub Actions.
