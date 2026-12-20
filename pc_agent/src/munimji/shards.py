"""Per-Financial-Year SQLite data sharding (WAL mode), checkpoints & archive integrity."""
from __future__ import annotations
import gzip
import hashlib
import json
import sqlite3
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from .paise import financial_year_for_date

def _now_iso() -> str:
    return datetime.now(timezone.utc).isoformat()

def _sha256_file(path: Path) -> str:
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()

class ShardManager:
    """Manages munimji_meta.db + per-FY SQLite shards (e.g. data/shards/FY2025-26.db)."""

    def __init__(self, data_dir: str | Path):
        self.data_dir = Path(data_dir)
        self.shards_dir = self.data_dir / "shards"
        self.archives_dir = self.data_dir / "archives"
        self.shards_dir.mkdir(parents=True, exist_ok=True)
        self.archives_dir.mkdir(parents=True, exist_ok=True)
        self.meta_path = self.data_dir / "munimji_meta.db"
        self._init_meta()

    def _connect(self, db_path: Path) -> sqlite3.Connection:
        conn = sqlite3.connect(str(db_path))
        conn.row_factory = sqlite3.Row
        conn.execute("PRAGMA journal_mode=WAL;")
        conn.execute("PRAGMA foreign_keys=ON;")
        return conn

    def _init_meta(self) -> None:
        with self._connect(self.meta_path) as conn:
            conn.executescript("""
                CREATE TABLE IF NOT EXISTS schema_migrations (
                    version TEXT PRIMARY KEY,
                    applied_at TEXT NOT NULL
                );
                CREATE TABLE IF NOT EXISTS company_profile (
                    company_id TEXT PRIMARY KEY,
                    company_name TEXT NOT NULL,
                    gstin TEXT DEFAULT '',
                    state_code TEXT DEFAULT '24',
                    books_from TEXT DEFAULT '20200401',
                    preset_id TEXT NOT NULL,
                    hybrid_modes_json TEXT NOT NULL DEFAULT '[]',
                    config_json TEXT NOT NULL DEFAULT '{}',
                    updated_at TEXT NOT NULL
                );
                CREATE TABLE IF NOT EXISTS sync_checkpoints (
                    company_name TEXT NOT NULL,
                    period_key TEXT NOT NULL,
                    last_alter_id INTEGER NOT NULL DEFAULT 0,
                    voucher_count INTEGER NOT NULL DEFAULT 0,
                    status TEXT NOT NULL,
                    updated_at TEXT NOT NULL,
                    PRIMARY KEY (company_name, period_key)
                );
                CREATE TABLE IF NOT EXISTS ledgers (
                    ledger_name TEXT PRIMARY KEY,
                    parent_group TEXT NOT NULL,
                    gstin TEXT DEFAULT '',
                    state_code TEXT DEFAULT '',
                    city_name_storage TEXT DEFAULT '',
                    opening_paise INTEGER NOT NULL DEFAULT 0,
                    closing_paise INTEGER NOT NULL DEFAULT 0,
                    tm_fld_bal_paise INTEGER,
                    alter_id INTEGER NOT NULL DEFAULT 0,
                    custom_udfs_json TEXT NOT NULL DEFAULT '{}'
                );
                CREATE TABLE IF NOT EXISTS stock_items (
                    item_name TEXT PRIMARY KEY,
                    parent_group TEXT DEFAULT '',
                    base_units TEXT DEFAULT 'kg',
                    hsn_code TEXT DEFAULT '',
                    gst_rate_pct REAL DEFAULT 5.0,
                    closing_qty REAL DEFAULT 0.0,
                    closing_value_paise INTEGER NOT NULL DEFAULT 0,
                    less_per_kg_master REAL DEFAULT 0.0,
                    custom_udfs_json TEXT NOT NULL DEFAULT '{}'
                );
                CREATE TABLE IF NOT EXISTS staging_vouchers (
                    client_tx_id TEXT PRIMARY KEY,
                    company_name TEXT NOT NULL,
                    status TEXT NOT NULL,
                    voucher_type TEXT NOT NULL,
                    date TEXT NOT NULL,
                    party_ledger_name TEXT DEFAULT '',
                    total_paise INTEGER NOT NULL DEFAULT 0,
                    payload_json TEXT NOT NULL,
                    custom_udfs_json TEXT NOT NULL DEFAULT '{}',
                    source TEXT NOT NULL DEFAULT 'mobile',
                    tally_remote_id TEXT DEFAULT '',
                    tally_response_json TEXT DEFAULT '{}',
                    created_by TEXT DEFAULT '',
                    created_at TEXT NOT NULL,
                    updated_at TEXT NOT NULL
                );
                CREATE TABLE IF NOT EXISTS shard_registry (
                    fy_label TEXT PRIMARY KEY,
                    db_path TEXT NOT NULL,
                    archive_path TEXT DEFAULT '',
                    voucher_count INTEGER NOT NULL DEFAULT 0,
                    sha256 TEXT DEFAULT '',
                    status TEXT NOT NULL DEFAULT 'active',
                    updated_at TEXT NOT NULL
                );
                CREATE TABLE IF NOT EXISTS bank_transactions (
                    tx_hash TEXT PRIMARY KEY,
                    account_name TEXT NOT NULL,
                    tx_date TEXT NOT NULL,
                    narration TEXT NOT NULL,
                    ref_no TEXT DEFAULT '',
                    debit_paise INTEGER NOT NULL DEFAULT 0,
                    credit_paise INTEGER NOT NULL DEFAULT 0,
                    balance_paise INTEGER NOT NULL DEFAULT 0,
                    matched_voucher_guid TEXT DEFAULT '',
                    status TEXT NOT NULL DEFAULT 'unmatched'
                );
                INSERT OR IGNORE INTO schema_migrations (version, applied_at)
                VALUES ('2.1.0', datetime('now'));
            """)

    def _shard_path(self, fy_label: str) -> Path:
        safe = fy_label.replace("/", "-").replace("..", "").strip()
        return self.shards_dir / f"{safe}.db"

    def ensure_shard(self, fy_label: str) -> Path:
        path = self._shard_path(fy_label)
        with self._connect(path) as conn:
            conn.executescript("""
                CREATE TABLE IF NOT EXISTS vouchers (
                    guid TEXT PRIMARY KEY,
                    remote_id TEXT,
                    alter_id INTEGER NOT NULL DEFAULT 0,
                    master_id INTEGER NOT NULL DEFAULT 0,
                    date TEXT NOT NULL,
                    fy TEXT NOT NULL,
                    voucher_type TEXT NOT NULL,
                    voucher_number TEXT NOT NULL,
                    party_ledger_name TEXT DEFAULT '',
                    party_gstin TEXT DEFAULT '',
                    narration TEXT DEFAULT '',
                    reference TEXT DEFAULT '',
                    total_paise INTEGER NOT NULL DEFAULT 0,
                    dr_total_paise INTEGER NOT NULL DEFAULT 0,
                    cr_total_paise INTEGER NOT NULL DEFAULT 0,
                    is_balanced INTEGER NOT NULL DEFAULT 1,
                    ledger_entries_json TEXT NOT NULL,
                    inventory_entries_json TEXT NOT NULL,
                    bill_allocations_json TEXT NOT NULL DEFAULT '[]',
                    bank_allocations_json TEXT NOT NULL DEFAULT '[]',
                    custom_udfs_json TEXT NOT NULL DEFAULT '{}',
                    updated_at TEXT NOT NULL
                );
                CREATE INDEX IF NOT EXISTS idx_vch_date ON vouchers(date);
                CREATE INDEX IF NOT EXISTS idx_vch_type ON vouchers(voucher_type);
                CREATE INDEX IF NOT EXISTS idx_vch_party ON vouchers(party_ledger_name);
            """)
        return path

    def upsert_voucher(self, voucher: dict[str, Any]) -> str:
        fy = voucher.get("fy") or financial_year_for_date(voucher["date"])
        shard = self.ensure_shard(fy)
        guid = voucher.get("guid") or voucher.get("remote_id")
        if not guid:
            raise ValueError("Voucher must include guid or remote_id")
        now = _now_iso()
        with self._connect(shard) as conn:
            conn.execute("""
                INSERT INTO vouchers (
                    guid, remote_id, alter_id, master_id, date, fy, voucher_type, voucher_number,
                    party_ledger_name, party_gstin, narration, reference, total_paise, dr_total_paise,
                    cr_total_paise, is_balanced, ledger_entries_json, inventory_entries_json,
                    bill_allocations_json, bank_allocations_json, custom_udfs_json, updated_at
                ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
                ON CONFLICT(guid) DO UPDATE SET
                    alter_id=excluded.alter_id,
                    date=excluded.date,
                    voucher_type=excluded.voucher_type,
                    voucher_number=excluded.voucher_number,
                    party_ledger_name=excluded.party_ledger_name,
                    party_gstin=excluded.party_gstin,
                    narration=excluded.narration,
                    reference=excluded.reference,
                    total_paise=excluded.total_paise,
                    dr_total_paise=excluded.dr_total_paise,
                    cr_total_paise=excluded.cr_total_paise,
                    is_balanced=excluded.is_balanced,
                    ledger_entries_json=excluded.ledger_entries_json,
                    inventory_entries_json=excluded.inventory_entries_json,
                    bill_allocations_json=excluded.bill_allocations_json,
                    bank_allocations_json=excluded.bank_allocations_json,
                    custom_udfs_json=excluded.custom_udfs_json,
                    updated_at=excluded.updated_at
            """, (
                guid, voucher.get("remote_id", guid), int(voucher.get("alter_id", 0)),
                int(voucher.get("master_id", 0)), voucher["date"].replace("-", ""), fy,
                voucher["voucher_type"], voucher.get("voucher_number", ""),
                voucher.get("party_ledger_name", ""), voucher.get("party_gstin", ""),
                voucher.get("narration", ""), voucher.get("reference", ""),
                int(voucher.get("total_paise", 0)), int(voucher.get("dr_total_paise", 0)),
                int(voucher.get("cr_total_paise", 0)), 1 if voucher.get("is_balanced", True) else 0,
                json.dumps(voucher.get("ledger_entries", [])),
                json.dumps(voucher.get("inventory_entries", [])),
                json.dumps(voucher.get("bill_allocations", [])),
                json.dumps(voucher.get("bank_allocations", [])),
                json.dumps(voucher.get("custom_udfs", {})), now,
            ))
            count = conn.execute("SELECT COUNT(*) FROM vouchers").fetchone()[0]
        with self._connect(self.meta_path) as mconn:
            mconn.execute("""
                INSERT INTO shard_registry (fy_label, db_path, voucher_count, sha256, status, updated_at)
                VALUES (?,?,?,?,?,?)
                ON CONFLICT(fy_label) DO UPDATE SET
                    voucher_count=excluded.voucher_count,
                    db_path=excluded.db_path,
                    updated_at=excluded.updated_at
            """, (fy, str(shard), count, _sha256_file(shard), "active", now))
        return fy

    def list_vouchers(self, fy_label: str | None = None, voucher_type: str | None = None, limit: int = 500) -> list[dict[str, Any]]:
        fy_list = [fy_label] if fy_label else [s["fy_label"] for s in self.list_shards()]
        rows_out: list[dict[str, Any]] = []
        for fy in fy_list:
            shard = self._shard_path(fy)
            if not shard.exists():
                continue
            with self._connect(shard) as conn:
                if voucher_type:
                    cur = conn.execute("SELECT * FROM vouchers WHERE voucher_type=? ORDER BY date DESC, voucher_number DESC LIMIT ?", (voucher_type, limit))
                else:
                    cur = conn.execute("SELECT * FROM vouchers ORDER BY date DESC, voucher_number DESC LIMIT ?", (limit,))
                for r in cur.fetchall():
                    rows_out.append({
                        "guid": r["guid"],
                        "remote_id": r["remote_id"],
                        "alter_id": r["alter_id"],
                        "master_id": r["master_id"],
                        "date": r["date"],
                        "fy": r["fy"],
                        "voucher_type": r["voucher_type"],
                        "voucher_number": r["voucher_number"],
                        "party_ledger_name": r["party_ledger_name"],
                        "party_gstin": r["party_gstin"],
                        "narration": r["narration"],
                        "reference": r["reference"],
                        "total_paise": r["total_paise"],
                        "dr_total_paise": r["dr_total_paise"],
                        "cr_total_paise": r["cr_total_paise"],
                        "is_balanced": bool(r["is_balanced"]),
                        "ledger_entries": json.loads(r["ledger_entries_json"]),
                        "inventory_entries": json.loads(r["inventory_entries_json"]),
                        "bill_allocations": json.loads(r["bill_allocations_json"]),
                        "bank_allocations": json.loads(r["bank_allocations_json"]),
                        "custom_udfs": json.loads(r["custom_udfs_json"]),
                    })
        return rows_out

    def upsert_ledger(self, ledger: dict[str, Any]) -> None:
        with self._connect(self.meta_path) as conn:
            conn.execute("""
                INSERT INTO ledgers (
                    ledger_name, parent_group, gstin, state_code, city_name_storage,
                    opening_paise, closing_paise, tm_fld_bal_paise, alter_id, custom_udfs_json
                ) VALUES (?,?,?,?,?,?,?,?,?,?)
                ON CONFLICT(ledger_name) DO UPDATE SET
                    parent_group=excluded.parent_group,
                    gstin=excluded.gstin,
                    state_code=excluded.state_code,
                    city_name_storage=excluded.city_name_storage,
                    opening_paise=excluded.opening_paise,
                    closing_paise=excluded.closing_paise,
                    tm_fld_bal_paise=excluded.tm_fld_bal_paise,
                    alter_id=excluded.alter_id,
                    custom_udfs_json=excluded.custom_udfs_json
            """, (
                ledger["ledger_name"], ledger["parent_group"], ledger.get("gstin", ""),
                ledger.get("state_code", ""), ledger.get("city_name_storage", ""),
                int(ledger.get("opening_paise", 0)), int(ledger.get("closing_paise", 0)),
                int(ledger["tm_fld_bal_paise"]) if ledger.get("tm_fld_bal_paise") is not None else None,
                int(ledger.get("alter_id", 0)), json.dumps(ledger.get("custom_udfs", {})),
            ))

    def list_ledgers(self) -> list[dict[str, Any]]:
        with self._connect(self.meta_path) as conn:
            rows = conn.execute("SELECT * FROM ledgers ORDER BY ledger_name").fetchall()
            return [{
                "ledger_name": r["ledger_name"],
                "parent_group": r["parent_group"],
                "gstin": r["gstin"],
                "state_code": r["state_code"],
                "city_name_storage": r["city_name_storage"],
                "opening_paise": r["opening_paise"],
                "closing_paise": r["closing_paise"],
                "tm_fld_bal_paise": r["tm_fld_bal_paise"],
                "custom_udfs": json.loads(r["custom_udfs_json"]),
            } for r in rows]

    def record_checkpoint(self, company_name: str, period_key: str, last_alter_id: int, voucher_count: int, status: str) -> None:
        with self._connect(self.meta_path) as conn:
            conn.execute("""
                INSERT INTO sync_checkpoints (company_name, period_key, last_alter_id, voucher_count, status, updated_at)
                VALUES (?,?,?,?,?,?)
                ON CONFLICT(company_name, period_key) DO UPDATE SET
                    last_alter_id=excluded.last_alter_id,
                    voucher_count=excluded.voucher_count,
                    status=excluded.status,
                    updated_at=excluded.updated_at
            """, (company_name, period_key, int(last_alter_id), int(voucher_count), status, _now_iso()))

    def get_checkpoints(self, company_name: str) -> dict[str, dict[str, Any]]:
        with self._connect(self.meta_path) as conn:
            rows = conn.execute("SELECT * FROM sync_checkpoints WHERE company_name=?", (company_name,)).fetchall()
            return {r["period_key"]: dict(r) for r in rows}

    def list_shards(self) -> list[dict[str, Any]]:
        with self._connect(self.meta_path) as conn:
            rows = conn.execute("SELECT * FROM shard_registry ORDER BY fy_label DESC").fetchall()
            return [dict(r) for r in rows]

    def archive_shard(self, fy_label: str) -> dict[str, Any]:
        """Compress an FY shard to gzipped JSON snapshot with SHA-256 checksum (Firebase Spark friendly)."""
        vouchers = self.list_vouchers(fy_label=fy_label, limit=1_000_000)
        archive_file = self.archives_dir / f"{fy_label}_archive.json.gz"
        payload = json.dumps({"fy": fy_label, "archived_at": _now_iso(), "voucher_count": len(vouchers), "vouchers": vouchers}, separators=(",", ":")).encode("utf-8")
        with gzip.open(archive_file, "wb") as gz:
            gz.write(payload)
        digest = _sha256_file(archive_file)
        with self._connect(self.meta_path) as conn:
            conn.execute(
                "UPDATE shard_registry SET archive_path=?, sha256=?, status='archived', updated_at=? WHERE fy_label=?",
                (str(archive_file), digest, _now_iso(), fy_label),
            )
        return {
            "fy_label": fy_label,
            "voucher_count": len(vouchers),
            "archive_path": str(archive_file),
            "archive_size_bytes": archive_file.stat().st_size,
            "sha256": digest,
            "status": "archived",
        }
