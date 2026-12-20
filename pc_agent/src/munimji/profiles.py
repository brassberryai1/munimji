"""Multi-business profile engine (31 industry presets + hybrid activity modes)."""
from __future__ import annotations
import json
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

from .shards import ShardManager

def load_business_config(config_path: Path | None = None) -> dict[str, Any]:
    if config_path is None:
        candidates = [
            Path(__file__).resolve().parents[3] / "config" / "business_types_config.json",
            Path(__file__).resolve().parents[2] / "config" / "business_types_config.json",
            Path("config/business_types_config.json"),
        ]
        for c in candidates:
            if c.exists():
                config_path = c
                break
    if config_path is None or not config_path.exists():
        raise FileNotFoundError("business_types_config.json not found")
    return json.loads(config_path.read_text(encoding="utf-8"))

class BusinessProfileEngine:
    def __init__(self, shards: ShardManager, config_path: Path | None = None):
        self.shards = shards
        self.config = load_business_config(config_path)
        self.presets_by_id = {p["id"]: p for p in self.config["presets"]}
        self.modes_by_id = {m["id"]: m for m in self.config["hybrid_activity_modes"]}

    def list_presets(self) -> dict[str, Any]:
        return {
            "config_version": self.config["config_version"],
            "default_preset": self.config["default_preset"],
            "preset_count": len(self.config["presets"]),
            "hybrid_activity_modes": self.config["hybrid_activity_modes"],
            "presets": self.config["presets"],
            "active_profile": self.get_active_profile(),
        }

    def get_active_profile(self, company_id: str = "default") -> dict[str, Any] | None:
        with self.shards._connect(self.shards.meta_path) as conn:
            r = conn.execute("SELECT * FROM company_profile WHERE company_id=?", (company_id,)).fetchone()
            if not r:
                return None
            return {
                "company_id": r["company_id"],
                "company_name": r["company_name"],
                "gstin": r["gstin"],
                "state_code": r["state_code"],
                "books_from": r["books_from"],
                "preset_id": r["preset_id"],
                "hybrid_modes": json.loads(r["hybrid_modes_json"]),
                "config": json.loads(r["config_json"]),
                "updated_at": r["updated_at"],
            }

    def apply_profile(
        self,
        company_name: str,
        preset_id: str,
        hybrid_modes: list[str] | None = None,
        gstin: str = "",
        state_code: str = "24",
        books_from: str = "20200401",
        company_id: str = "default",
    ) -> dict[str, Any]:
        if preset_id not in self.presets_by_id:
            raise ValueError(f"Unknown preset_id {preset_id!r}; expected one of {len(self.presets_by_id)} presets")
        modes = hybrid_modes or []
        unknown = [m for m in modes if m not in self.modes_by_id]
        if unknown:
            raise ValueError(f"Unknown hybrid_modes: {unknown}")
        base = self.presets_by_id[preset_id]
        enabled_modules = set(k for k, v in base["features"].items() if v)
        for m in modes:
            enabled_modules.update(self.modes_by_id[m]["enables"])
        merged_cfg = {
            "preset_name": base["name"],
            "category": base["category"],
            "default_hsn_sac": base["default_hsn_sac"],
            "default_gst_rate_pct": base["default_gst_rate_pct"],
            "units": base["units"],
            "recommended_udfs": base["recommended_udfs"],
            "enabled_modules": sorted(enabled_modules),
            "is_hybrid": len(modes) > 1 or base["category"] == "Hybrid",
        }
        now = datetime.now(timezone.utc).isoformat()
        with self.shards._connect(self.shards.meta_path) as conn:
            conn.execute("""
                INSERT INTO company_profile (
                    company_id, company_name, gstin, state_code, books_from,
                    preset_id, hybrid_modes_json, config_json, updated_at
                ) VALUES (?,?,?,?,?,?,?,?,?)
                ON CONFLICT(company_id) DO UPDATE SET
                    company_name=excluded.company_name,
                    gstin=excluded.gstin,
                    state_code=excluded.state_code,
                    books_from=excluded.books_from,
                    preset_id=excluded.preset_id,
                    hybrid_modes_json=excluded.hybrid_modes_json,
                    config_json=excluded.config_json,
                    updated_at=excluded.updated_at
            """, (
                company_id, company_name, gstin, state_code, books_from,
                preset_id, json.dumps(modes), json.dumps(merged_cfg), now,
            ))
        return self.get_active_profile(company_id) or {}
