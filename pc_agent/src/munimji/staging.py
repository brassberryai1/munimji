"""Strict two-phase staging gate preventing direct Mobile -> TallyPrime writes."""
from __future__ import annotations
import json
import uuid
from datetime import datetime, timezone
from typing import Any, Callable

from .shards import ShardManager
from .tally_xml import build_import_voucher_xml, parse_import_response, deterministic_remote_id

VALID_TRANSITIONS: dict[str, set[str]] = {
    "MOBILE_DRAFT": {"PC_PENDING", "REJECTED"},
    "PC_PENDING": {"OWNER_APPROVED", "REJECTED"},
    "OWNER_APPROVED": {"TALLY_IMPORTED", "TALLY_ERROR", "REJECTED"},
    "TALLY_ERROR": {"OWNER_APPROVED", "REJECTED"},
    "TALLY_IMPORTED": set(),
    "REJECTED": set(),
}

def _now() -> str:
    return datetime.now(timezone.utc).isoformat()

class StagingGate:
    def __init__(self, shards: ShardManager):
        self.shards = shards

    def submit_draft(self, company_name: str, voucher: dict[str, Any], created_by: str = "mobile_owner", source: str = "mobile", submit_for_pc_review: bool = True) -> dict[str, Any]:
        client_tx_id = voucher.get("client_tx_id") or str(uuid.uuid4())
        # Enforce double-entry balance before accepting even a draft for PC review
        ledgers = voucher.get("ledger_entries", [])
        dr = sum(abs(int(l["amount_paise"])) for l in ledgers if int(l["amount_paise"]) < 0)
        cr = sum(int(l["amount_paise"]) for l in ledgers if int(l["amount_paise"]) > 0)
        if ledgers and abs(dr - cr) > 1:
            raise ValueError(f"Double-entry mismatch: Debit {dr} paise != Credit {cr} paise")
        total = max(dr, cr) if ledgers else int(voucher.get("total_paise", 0))
        status = "PC_PENDING" if submit_for_pc_review else "MOBILE_DRAFT"
        remote_id = deterministic_remote_id(company_name, voucher["voucher_type"], voucher.get("voucher_number", ""), voucher["date"].replace("-", ""), client_tx_id)
        now = _now()
        with self.shards._connect(self.shards.meta_path) as conn:
            conn.execute("""
                INSERT INTO staging_vouchers (
                    client_tx_id, company_name, status, voucher_type, date, party_ledger_name,
                    total_paise, payload_json, custom_udfs_json, source, tally_remote_id,
                    created_by, created_at, updated_at
                ) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)
            """, (
                client_tx_id, company_name, status, voucher["voucher_type"],
                voucher["date"].replace("-", ""), voucher.get("party_ledger_name", ""),
                total, json.dumps({**voucher, "client_tx_id": client_tx_id, "remote_id": remote_id}),
                json.dumps(voucher.get("custom_udfs", {})), source, remote_id, created_by, now, now,
            ))
        return self.get_item(client_tx_id)

    def get_item(self, client_tx_id: str) -> dict[str, Any]:
        with self.shards._connect(self.shards.meta_path) as conn:
            r = conn.execute("SELECT * FROM staging_vouchers WHERE client_tx_id=?", (client_tx_id,)).fetchone()
            if not r:
                raise KeyError(f"Staging voucher {client_tx_id} not found")
            return {
                "client_tx_id": r["client_tx_id"],
                "company_name": r["company_name"],
                "status": r["status"],
                "voucher_type": r["voucher_type"],
                "date": r["date"],
                "party_ledger_name": r["party_ledger_name"],
                "total_paise": r["total_paise"],
                "payload": json.loads(r["payload_json"]),
                "custom_udfs": json.loads(r["custom_udfs_json"]),
                "source": r["source"],
                "tally_remote_id": r["tally_remote_id"],
                "tally_response": json.loads(r["tally_response_json"]),
                "created_by": r["created_by"],
                "created_at": r["created_at"],
                "updated_at": r["updated_at"],
            }

    def list_items(self, status: str | None = None) -> list[dict[str, Any]]:
        with self.shards._connect(self.shards.meta_path) as conn:
            if status:
                rows = conn.execute("SELECT client_tx_id FROM staging_vouchers WHERE status=? ORDER BY updated_at DESC", (status,)).fetchall()
            else:
                rows = conn.execute("SELECT client_tx_id FROM staging_vouchers ORDER BY updated_at DESC").fetchall()
        return [self.get_item(r["client_tx_id"]) for r in rows]

    def transition(self, client_tx_id: str, new_status: str) -> dict[str, Any]:
        item = self.get_item(client_tx_id)
        cur = item["status"]
        if new_status not in VALID_TRANSITIONS.get(cur, set()):
            raise PermissionError(f"Blocked invalid staging transition {cur} -> {new_status} (PC confirmation gate)")
        with self.shards._connect(self.shards.meta_path) as conn:
            conn.execute("UPDATE staging_vouchers SET status=?, updated_at=? WHERE client_tx_id=?", (new_status, _now(), client_tx_id))
        return self.get_item(client_tx_id)

    def confirm_and_push(
        self,
        client_tx_id: str,
        owner_approved: bool,
        backup_confirmed: bool,
        tally_sender: Callable[[str], str],
    ) -> dict[str, Any]:
        """Execute Phase 2 PC approval & idempotent Tally XML push."""
        if not owner_approved:
            raise PermissionError("Explicit owner approval on PC is required before writing to TallyPrime")
        if not backup_confirmed:
            raise PermissionError("Confirm Tally company backup exists before executing write-back")
        item = self.get_item(client_tx_id)
        if item["status"] == "MOBILE_DRAFT":
            raise PermissionError("Cannot push MOBILE_DRAFT directly to TallyPrime; move to PC_PENDING first")
        if item["status"] == "PC_PENDING":
            item = self.transition(client_tx_id, "OWNER_APPROVED")
        if item["status"] not in {"OWNER_APPROVED", "TALLY_ERROR"}:
            raise PermissionError(f"Voucher in status {item['status']} cannot be pushed to TallyPrime")

        xml_payload = build_import_voucher_xml(item["company_name"], item["payload"])
        raw_resp = tally_sender(xml_payload)
        parsed = parse_import_response(raw_resp)
        target_status = "TALLY_IMPORTED" if parsed.ok else "TALLY_ERROR"
        resp_info = {
            "ok": parsed.ok,
            "created": parsed.created,
            "altered": parsed.altered,
            "errors": parsed.errors,
            "exceptions": parsed.exceptions,
            "line_errors": parsed.line_errors,
            "xml_preview_bytes": len(xml_payload.encode("utf-8")),
        }
        with self.shards._connect(self.shards.meta_path) as conn:
            conn.execute(
                "UPDATE staging_vouchers SET status=?, tally_response_json=?, updated_at=? WHERE client_tx_id=?",
                (target_status, json.dumps(resp_info), _now(), client_tx_id),
            )
        return self.get_item(client_tx_id)
