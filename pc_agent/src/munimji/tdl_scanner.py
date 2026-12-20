"""Dynamic TDL / UDF auto-discovery scanner preserving exact spellings & detecting conflicts."""
from __future__ import annotations
import json
import re
from pathlib import Path
from typing import Any

UDF_DECL_RE = re.compile(
    r"^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*(String|Number|Amount|Date|Logical|Aggregate|Rate|Quantity)\s*:\s*(\d+)",
    re.IGNORECASE,
)
SYSTEM_UDF_RE = re.compile(r"^\s*\[\s*System\s*:\s*UDF\s*\]", re.IGNORECASE)
SECTION_RE = re.compile(r"^\s*\[")
STORAGE_RE = re.compile(r"\bStorage\s*:\s*([A-Za-z_][A-Za-z0-9_]*)", re.IGNORECASE)

def read_tdl_text(path: Path) -> str:
    raw = path.read_bytes()
    for enc in ("utf-8-sig", "utf-16", "windows-1252", "latin-1"):
        try:
            return raw.decode(enc)
        except UnicodeDecodeError:
            continue
    return raw.decode("latin-1", errors="replace")

def strip_comments(text: str) -> list[tuple[int, str]]:
    """Strip /* ... */ and ; comments while preserving exact 1-based line numbers."""
    text_no_block = re.sub(r"/\*.*?\*/", lambda m: "\n" * m.group(0).count("\n"), text, flags=re.DOTALL)
    out: list[tuple[int, str]] = []
    for idx, line in enumerate(text_no_block.splitlines(), start=1):
        clean = line.split(";", 1)[0]
        out.append((idx, clean))
    return out

def infer_object_level(lines: list[tuple[int, str]], udf_name: str) -> str:
    current_header = ""
    for _, line in lines:
        if SECTION_RE.match(line):
            current_header = line.lower()
        if re.search(rf"\b{re.escape(udf_name)}\b", line):
            if "inventory" in current_header or "ei inv" in current_header or "batch" in current_header:
                return "InventoryEntry"
            if "ledger" in current_header:
                return "Ledger"
            if "stock" in current_header:
                return "StockItem"
            if "company" in current_header or "cmp" in current_header:
                return "Company"
    return "Voucher"

def scan_tdl_folder(folder: str | Path) -> dict[str, Any]:
    folder_path = Path(folder)
    if not folder_path.exists():
        raise FileNotFoundError(f"TDL folder not found: {folder_path}")

    files = sorted([p for p in folder_path.iterdir() if p.is_file() and p.suffix.lower() in {".tdl", ".txt"}])
    discovered: dict[str, dict[str, Any]] = {}
    conflicts: list[dict[str, Any]] = []

    for f in files:
        text = read_tdl_text(f)
        lines = strip_comments(text)
        in_udf_section = False
        for lineno, line in lines:
            if SYSTEM_UDF_RE.match(line):
                in_udf_section = True
                continue
            if SECTION_RE.match(line):
                in_udf_section = False
                continue
            if not in_udf_section:
                continue
            m = UDF_DECL_RE.match(line)
            if not m:
                continue
            name, dtype, index_str = m.group(1), m.group(2).capitalize(), int(m.group(3))
            obj_level = infer_object_level(lines, name)
            entry = {
                "name": name,
                "data_type": dtype,
                "index": index_str,
                "index_verified": True,
                "object_level": obj_level,
                "source_file": f.name,
                "source_line": lineno,
                "xml_tag": f"UDF:{name}.LIST",
            }
            if name in discovered:
                prev = discovered[name]
                if prev["data_type"].lower() != dtype.lower() or prev["index"] != index_str:
                    conflicts.append({
                        "udf_name": name,
                        "first": prev,
                        "second": entry,
                    })
            else:
                discovered[name] = entry

    return {
        "scanned_files": [f.name for f in files],
        "udf_count": len(discovered),
        "conflicts": conflicts,
        "udfs": list(discovered.values()),
    }

def generate_helper_tdl(udfs: list[dict[str, Any]]) -> str:
    """Generate read-only Tally XML helper TDL using exact discovered UDF spellings."""
    vch_udfs = [u["name"] for u in udfs if u.get("object_level", "Voucher") in {"Voucher", "Company"}]
    inv_udfs = [f"AllInventoryEntries.{u['name']}" for u in udfs if u.get("object_level") == "InventoryEntry"]
    led_udfs = [u["name"] for u in udfs if u.get("object_level") == "Ledger"]
    stk_udfs = [u["name"] for u in udfs if u.get("object_level") == "StockItem"]

    lines = [
        "; MunimJi v2.1.0 Auto-Generated Read-Only UDF Helper TDL",
        "[Collection: MunimJiVouchersWithUDF]",
        "    Type  : Voucher",
        "    Fetch : Date, VoucherNumber, VoucherTypeName, PartyLedgerName, GUID, RemoteID, AlterID, MasterID, Narration, Reference",
    ]
    if vch_udfs:
        lines.append("    Fetch : " + ", ".join(vch_udfs))
    if inv_udfs:
        lines.append("    Fetch : " + ", ".join(inv_udfs))
    lines += [
        "",
        "[Collection: MunimJiLedgersWithUDF]",
        "    Type  : Ledger",
        "    Fetch : Name, Parent, GUID, AlterID, OpeningBalance, ClosingBalance, PartyGSTIN, StateName" + (", " + ", ".join(led_udfs) if led_udfs else ""),
        "",
        "[Collection: MunimJiStockItemsWithUDF]",
        "    Type  : StockItem",
        "    Fetch : Name, Parent, GUID, AlterID, BaseUnits, ClosingBalance, ClosingValue, HSNCode" + (", " + ", ".join(stk_udfs) if stk_udfs else ""),
    ]
    return "\n".join(lines) + "\n"
