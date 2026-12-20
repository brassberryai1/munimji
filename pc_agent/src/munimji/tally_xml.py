"""TallyPrime XML integration with multi-step amount hierarchy & byte-for-byte UDF round-trip."""
from __future__ import annotations
import json
import re
import uuid
import xml.etree.ElementTree as ET
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any
from xml.sax.saxutils import escape as xml_escape

from .paise import to_paise, from_paise_str, financial_year_for_date

_ILLEGAL_XML_CHARS = re.compile(r"[\x00-\x08\x0b\x0c\x0e-\x1f\ufffe\uffff]")

def sanitize_xml_text(value: Any) -> str:
    if value is None:
        return ""
    return _ILLEGAL_XML_CHARS.sub("", str(value))

def esc(value: Any) -> str:
    return xml_escape(sanitize_xml_text(value), {'"': "&quot;", "'": "&apos;"})

def load_udf_registry(registry_path: Path | None = None) -> dict[str, dict[str, Any]]:
    if registry_path is None:
        # Resolve relative to package or root config/
        candidates = [
            Path(__file__).resolve().parents[3] / "config" / "udf_registry.json",
            Path(__file__).resolve().parents[2] / "config" / "udf_registry.json",
            Path("config/udf_registry.json"),
        ]
        for c in candidates:
            if c.exists():
                registry_path = c
                break
    if registry_path is None or not registry_path.exists():
        return {}
    data = json.loads(registry_path.read_text(encoding="utf-8"))
    return {item["name"]: item for item in data.get("udfs", [])}

def deterministic_remote_id(company_name: str, voucher_type: str, voucher_no: str, date_ymd: str, client_tx_id: str | None = None) -> str:
    """Create deterministic idempotent REMOTEID/GUID so retries never duplicate Tally vouchers."""
    seed = client_tx_id or f"{company_name}|{voucher_type}|{voucher_no}|{date_ymd}"
    return str(uuid.uuid5(uuid.NAMESPACE_URL, f"munimji://tally/{seed}"))

def _text(el: ET.Element | None, tag: str) -> str:
    if el is None:
        return ""
    node = el.find(tag)
    return (node.text or "").strip() if node is not None else ""

def _parse_bool(raw: str) -> bool:
    return raw.strip().lower() in {"yes", "true", "1", "y"}

def _extract_udfs_from_element(el: ET.Element, registry: dict[str, dict[str, Any]]) -> dict[str, Any]:
    """Extract both registered and unknown UDF:* tags verbatim so zero UDF data is lost."""
    found: dict[str, Any] = {}
    for child in el:
        tag = child.tag
        udf_local = None
        if tag.startswith("UDF:"):
            udf_local = tag[4:]
        elif tag.startswith("{TallyUDF}"):
            udf_local = tag[len("{TallyUDF}"):]
        if udf_local is not None:
            # e.g. UDF:DESPATCHTDESTNAME.LIST or {TallyUDF}DESPATCHTDESTNAME.LIST -> DESPATCHTDESTNAME
            clean = udf_local.split(".")[0]
            # Map case-insensitively back to exact registered spelling (e.g., despatchtDestName)
            canonical = next((k for k in registry if k.lower() == clean.lower()), clean)
            inner_vals = [((g.text or "").strip()) for g in child if g.text and g.text.strip()]
            if inner_vals:
                found[canonical] = inner_vals[0] if len(inner_vals) == 1 else inner_vals
            elif child.text and child.text.strip():
                found[canonical] = child.text.strip()
        elif tag in registry:
            val = (child.text or "").strip()
            if val != "":
                found[tag] = val
    return found

def _signed_paise(raw_amount: str, is_deemed_positive_raw: str) -> int:
    """Tally sign convention: Debit (ISDEEMEDPOSITIVE=Yes) is negative; Credit is positive."""
    if not raw_amount:
        return 0
    p = to_paise(raw_amount)
    if is_deemed_positive_raw:
        is_debit = _parse_bool(is_deemed_positive_raw)
        return -abs(p) if is_debit else abs(p)
    return p

def extract_voucher_entries_and_total(v_el: ET.Element, registry: dict[str, dict[str, Any]] | None = None) -> dict[str, Any]:
    """
    Multi-step hierarchy for Tally XML amount extraction (MunimJi v2.0/v2.1 fix):
      Step 1: Ledger allocations from ALLLEDGERENTRIES.LIST / LEDGERENTRIES.LIST
      Step 2: Recover nested ACCOUNTINGALLOCATIONS.LIST inside ALLINVENTORYENTRIES.LIST
              when Tally omits top-level ledger rows (common in Invoice-mode exports)
      Step 3: Recover BANKALLOCATIONS.LIST & BILLALLOCATIONS.LIST references
      Step 4: Compute voucher total from (a) positive side sum, (b) negative side sum,
              (c) inventory sum, (d) top-level <AMOUNT> fallback — preventing zero/wrong totals!
    """
    reg = registry if registry is not None else load_udf_registry()
    ledger_lines: list[dict[str, Any]] = []
    inventory_lines: list[dict[str, Any]] = []
    bill_refs: list[dict[str, Any]] = []
    bank_refs: list[dict[str, Any]] = []

    # Step 1: top-level ledger entries
    for list_tag in ("ALLLEDGERENTRIES.LIST", "LEDGERENTRIES.LIST"):
        for le in v_el.findall(list_tag):
            lname = _text(le, "LEDGERNAME")
            raw_amt = _text(le, "AMOUNT")
            is_dp = _text(le, "ISDEEMEDPOSITIVE")
            paise_val = _signed_paise(raw_amt, is_dp)
            if not lname and paise_val == 0:
                continue
            row = {
                "ledger_name": lname,
                "amount_paise": paise_val,
                "is_deemed_positive": (paise_val < 0) if is_dp == "" else _parse_bool(is_dp),
                "source": list_tag,
                "custom_udfs": _extract_udfs_from_element(le, reg),
            }
            ledger_lines.append(row)
            for ba in le.findall("BILLALLOCATIONS.LIST"):
                bill_refs.append({
                    "ledger_name": lname,
                    "name": _text(ba, "NAME"),
                    "bill_type": _text(ba, "BILLTYPE"),
                    "amount_paise": _signed_paise(_text(ba, "AMOUNT"), _text(ba, "ISDEEMEDPOSITIVE") or is_dp),
                })
            for bk in le.findall("BANKALLOCATIONS.LIST"):
                bank_refs.append({
                    "ledger_name": lname,
                    "transaction_type": _text(bk, "TRANSACTIONTYPE"),
                    "instrument_number": _text(bk, "INSTRUMENTNUMBER"),
                    "instrument_date": _text(bk, "INSTRUMENTDATE"),
                    "bankers_date": _text(bk, "BANKERSDATE"),
                    "amount_paise": _signed_paise(_text(bk, "AMOUNT"), _text(bk, "ISDEEMEDPOSITIVE") or is_dp),
                })

    # Step 2: inventory entries + nested ACCOUNTINGALLOCATIONS.LIST recovery
    existing_ledger_keys = {(l["ledger_name"], l["amount_paise"]) for l in ledger_lines}
    inv_total_abs = 0
    for inv_tag in ("ALLINVENTORYENTRIES.LIST", "INVENTORYENTRIES.LIST"):
        for ie in v_el.findall(inv_tag):
            item_name = _text(ie, "STOCKITEMNAME")
            raw_amt = _text(ie, "AMOUNT")
            is_dp = _text(ie, "ISDEEMEDPOSITIVE")
            item_paise = _signed_paise(raw_amt, is_dp)
            inv_total_abs += abs(item_paise)
            inv_row = {
                "stock_item_name": item_name,
                "billed_qty": _text(ie, "BILLEDQTY") or _text(ie, "ACTUALQTY"),
                "actual_qty": _text(ie, "ACTUALQTY"),
                "rate": _text(ie, "RATE"),
                "amount_paise": item_paise,
                "hsn_code": _text(ie, "GSTHSNNAME") or _text(ie, "HSNCODE"),
                "custom_udfs": _extract_udfs_from_element(ie, reg),
            }
            inventory_lines.append(inv_row)
            for aa in ie.findall("ACCOUNTINGALLOCATIONS.LIST"):
                al_name = _text(aa, "LEDGERNAME")
                al_amt = _signed_paise(_text(aa, "AMOUNT"), _text(aa, "ISDEEMEDPOSITIVE") or is_dp)
                if al_name and (al_name, al_amt) not in existing_ledger_keys:
                    # Only recover if not already represented at top level
                    ledger_lines.append({
                        "ledger_name": al_name,
                        "amount_paise": al_amt,
                        "is_deemed_positive": al_amt < 0,
                        "source": "ACCOUNTINGALLOCATIONS.LIST",
                        "custom_udfs": _extract_udfs_from_element(aa, reg),
                    })
                    existing_ledger_keys.add((al_name, al_amt))

    # Step 4: Multi-step total hierarchy
    dr_total = sum(abs(l["amount_paise"]) for l in ledger_lines if l["amount_paise"] < 0)
    cr_total = sum(l["amount_paise"] for l in ledger_lines if l["amount_paise"] > 0)
    top_level_amt = abs(to_paise(_text(v_el, "AMOUNT")))
    if dr_total > 0 and cr_total > 0:
        total_paise = max(dr_total, cr_total)
        total_source = "ledger_dr_cr"
    elif dr_total > 0 or cr_total > 0:
        total_paise = max(dr_total, cr_total)
        total_source = "ledger_single_side"
    elif inv_total_abs > 0:
        total_paise = inv_total_abs
        total_source = "inventory_sum"
    elif top_level_amt > 0:
        total_paise = top_level_amt
        total_source = "voucher_amount_fallback"
    else:
        total_paise = 0
        total_source = "empty"

    date_ymd = _text(v_el, "DATE")
    vch_type = _text(v_el, "VOUCHERTYPENAME")
    vch_no = _text(v_el, "VOUCHERNUMBER")
    guid = _text(v_el, "GUID") or _text(v_el, "REMOTEID")
    return {
        "guid": guid,
        "remote_id": _text(v_el, "REMOTEID") or guid,
        "alter_id": int(_text(v_el, "ALTERID") or "0"),
        "master_id": int(_text(v_el, "MASTERID") or "0"),
        "date": date_ymd,
        "fy": financial_year_for_date(date_ymd) if len(date_ymd) == 8 and date_ymd.isdigit() else "",
        "voucher_type": vch_type,
        "voucher_number": vch_no,
        "party_ledger_name": _text(v_el, "PARTYLEDGERNAME"),
        "party_gstin": _text(v_el, "PARTYGSTIN"),
        "narration": _text(v_el, "NARRATION"),
        "reference": _text(v_el, "REFERENCE"),
        "total_paise": total_paise,
        "dr_total_paise": dr_total,
        "cr_total_paise": cr_total,
        "is_balanced": (dr_total == cr_total) if ledger_lines else True,
        "balance_diff_paise": abs(dr_total - cr_total),
        "total_source": total_source,
        "ledger_entries": ledger_lines,
        "inventory_entries": inventory_lines,
        "bill_allocations": bill_refs,
        "bank_allocations": bank_refs,
        "custom_udfs": _extract_udfs_from_element(v_el, reg),
    }

def parse_vouchers_xml(xml_text: str, registry: dict[str, dict[str, Any]] | None = None) -> list[dict[str, Any]]:
    """Parse TallyPrime XML export response containing one or many <VOUCHER> nodes."""
    cleaned = _ILLEGAL_XML_CHARS.sub("", xml_text)
    if "UDF:" in cleaned and "xmlns:UDF=" not in cleaned:
        cleaned = re.sub(r"<(ENVELOPE|TALLYMESSAGE)(\s|>)", r'<\1 xmlns:UDF="TallyUDF"\2', cleaned, count=1)
    root = ET.fromstring(cleaned)
    reg = registry if registry is not None else load_udf_registry()
    vouchers = []
    for v_el in root.iter("VOUCHER"):
        if v_el.attrib.get("ACTION", "").lower() == "delete":
            continue
        vouchers.append(extract_voucher_entries_and_total(v_el, reg))
    return vouchers

def build_export_vouchers_xml(company_name: str, from_ymd: str, to_ymd: str, min_alter_id: int = 0) -> str:
    """Build Tally XML export request for a chunked date window with optional ALTERID delta filter."""
    filter_block = ""
    if min_alter_id > 0:
        filter_block = f"""
        <SYSTEM TYPE="Formulae" NAME="MunimJiAlterFilter">$AlterID &gt; {int(min_alter_id)}</SYSTEM>"""
    return f"""<ENVELOPE>
  <HEADER>
    <VERSION>1</VERSION>
    <TALLYREQUEST>Export</TALLYREQUEST>
    <TYPE>Collection</TYPE>
    <ID>MunimJiVouchersWithUDF</ID>
  </HEADER>
  <BODY>
    <DESC>
      <STATICVARIABLES>
        <SVCURRENTCOMPANY>{esc(company_name)}</SVCURRENTCOMPANY>
        <SVFROMDATE>{esc(from_ymd)}</SVFROMDATE>
        <SVTODATE>{esc(to_ymd)}</SVTODATE>
        <SVEXPORTFORMAT>$$SysName:XML</SVEXPORTFORMAT>
      </STATICVARIABLES>
      <TDL>
        <TDLMESSAGE>
          <COLLECTION NAME="MunimJiVouchersWithUDF">
            <TYPE>Voucher</TYPE>
            <FETCH>Date,VoucherNumber,VoucherTypeName,PartyLedgerName,PartyGSTIN,GUID,RemoteID,AlterID,MasterID,Narration,Reference,Amount</FETCH>
            <FETCH>TDLFREIGHT,ShGrandTotal,ShWeightLess,ShWeightLessT,VmeterTotal,IsMultiMeterDetail</FETCH>
            <FETCH>despatchthroughName,despatchtDestName,BasicShippedBy,BasicShippedBy1,BasicShippedDEST,BasicFinalDestination</FETCH>
            <FETCH>EnableDespatchthrough,EnableDespatchtDest,EIBuyercityname,OTSCustomizedFormat</FETCH>
            <FETCH>AllLedgerEntries.*,AllInventoryEntries.*</FETCH>
          </COLLECTION>{filter_block}
        </TDLMESSAGE>
      </TDL>
    </DESC>
  </BODY>
</ENVELOPE>"""

def _udf_xml_block(udfs: dict[str, Any], registry: dict[str, dict[str, Any]], target_level: str) -> str:
    parts: list[str] = []
    for name, val in udfs.items():
        if val is None or val == "":
            continue
        meta = registry.get(name, {})
        obj_level = meta.get("object_level", "Voucher")
        if target_level == "Voucher" and obj_level not in {"Voucher", "Company"} and name in registry:
            continue
        if target_level == "InventoryEntry" and obj_level != "InventoryEntry" and name in registry:
            continue
        dtype = meta.get("data_type", "String")
        if isinstance(val, bool):
            sval = "Yes" if val else "No"
        elif dtype == "Amount" and isinstance(val, int):
            sval = from_paise_str(val)
        else:
            sval = str(val)
        parts.append(
            f'<UDF:{esc(name)}.LIST DESC="`{esc(name)}`" ISLIST="YES" TYPE="{esc(dtype)}">'
            f'<UDF:{esc(name)} DESC="`{esc(name)}`">{esc(sval)}</UDF:{esc(name)}>'
            f'</UDF:{esc(name)}.LIST>'
        )
    return "\n          ".join(parts)

def build_import_voucher_xml(company_name: str, voucher: dict[str, Any], registry: dict[str, dict[str, Any]] | None = None) -> str:
    """Build idempotent TallyPrime IMPORTDATA XML preserving all exact custom UDF tags."""
    reg = registry if registry is not None else load_udf_registry()
    date_ymd = voucher["date"].replace("-", "")
    if len(date_ymd) != 8 or not date_ymd.isdigit():
        raise ValueError(f"Voucher date must be YYYYMMDD, got {voucher['date']!r}")

    # Double-entry invariant check before serializing
    ledgers = voucher.get("ledger_entries", [])
    dr_sum = sum(abs(int(l["amount_paise"])) for l in ledgers if int(l["amount_paise"]) < 0)
    cr_sum = sum(int(l["amount_paise"]) for l in ledgers if int(l["amount_paise"]) > 0)
    if abs(dr_sum - cr_sum) > 1:
        raise ValueError(f"Unbalanced voucher: Dr={dr_sum} paise != Cr={cr_sum} paise")

    remote_id = voucher.get("remote_id") or deterministic_remote_id(
        company_name, voucher["voucher_type"], voucher.get("voucher_number", ""), date_ymd, voucher.get("client_tx_id")
    )
    ledger_xml = []
    for l in ledgers:
        amt = int(l["amount_paise"])
        is_dp = "Yes" if amt < 0 else "No"
        ledger_xml.append(f"""          <ALLLEDGERENTRIES.LIST>
            <LEDGERNAME>{esc(l["ledger_name"])}</LEDGERNAME>
            <ISDEEMEDPOSITIVE>{is_dp}</ISDEEMEDPOSITIVE>
            <AMOUNT>{from_paise_str(amt)}</AMOUNT>
          </ALLLEDGERENTRIES.LIST>""")

    inv_xml = []
    for ie in voucher.get("inventory_entries", []):
        amt = int(ie["amount_paise"])
        is_dp = "Yes" if amt < 0 else "No"
        ie_udfs = _udf_xml_block(ie.get("custom_udfs", {}), reg, "InventoryEntry")
        inv_xml.append(f"""          <ALLINVENTORYENTRIES.LIST>
            <STOCKITEMNAME>{esc(ie["stock_item_name"])}</STOCKITEMNAME>
            <ISDEEMEDPOSITIVE>{is_dp}</ISDEEMEDPOSITIVE>
            <RATE>{esc(ie.get("rate", ""))}</RATE>
            <ACTUALQTY>{esc(ie.get("actual_qty", ie.get("billed_qty", "")))}</ACTUALQTY>
            <BILLEDQTY>{esc(ie.get("billed_qty", ""))}</BILLEDQTY>
            <AMOUNT>{from_paise_str(amt)}</AMOUNT>
            {ie_udfs}
          </ALLINVENTORYENTRIES.LIST>""")

    vch_udfs = _udf_xml_block(voucher.get("custom_udfs", {}), reg, "Voucher")
    return f"""<ENVELOPE>
  <HEADER>
    <TALLYREQUEST>Import Data</TALLYREQUEST>
  </HEADER>
  <BODY>
    <IMPORTDATA>
      <REQUESTDESC>
        <REPORTNAME>Vouchers</REPORTNAME>
        <STATICVARIABLES>
          <SVCURRENTCOMPANY>{esc(company_name)}</SVCURRENTCOMPANY>
        </STATICVARIABLES>
      </REQUESTDESC>
      <REQUESTDATA>
        <TALLYMESSAGE xmlns:UDF="TallyUDF">
          <VOUCHER REMOTEID="{esc(remote_id)}" VCHTYPE="{esc(voucher["voucher_type"])}" ACTION="Create">
            <DATE>{esc(date_ymd)}</DATE>
            <GUID>{esc(remote_id)}</GUID>
            <VOUCHERTYPENAME>{esc(voucher["voucher_type"])}</VOUCHERTYPENAME>
            <VOUCHERNUMBER>{esc(voucher.get("voucher_number", ""))}</VOUCHERNUMBER>
            <PARTYLEDGERNAME>{esc(voucher.get("party_ledger_name", ""))}</PARTYLEDGERNAME>
            <PARTYGSTIN>{esc(voucher.get("party_gstin", ""))}</PARTYGSTIN>
            <NARRATION>{esc(voucher.get("narration", ""))}</NARRATION>
            <REFERENCE>{esc(voucher.get("reference", ""))}</REFERENCE>
            {vch_udfs}
{chr(10).join(ledger_xml)}
{chr(10).join(inv_xml)}
          </VOUCHER>
        </TALLYMESSAGE>
      </REQUESTDATA>
    </IMPORTDATA>
  </BODY>
</ENVELOPE>"""

@dataclass
class TallyImportResult:
    ok: bool
    created: int = 0
    altered: int = 0
    deleted: int = 0
    ignored: int = 0
    errors: int = 0
    exceptions: int = 0
    line_errors: list[str] = field(default_factory=list)
    raw_snippet: str = ""

def parse_import_response(xml_text: str) -> TallyImportResult:
    """
    Never trust HTTP 200 from TallyPrime! Explicitly inspect <CREATED>, <ALTERED>,
    <ERRORS>, <EXCEPTIONS>, <IGNORED>, and <LINEERROR>.
    """
    try:
        root = ET.fromstring(_ILLEGAL_XML_CHARS.sub("", xml_text))
    except ET.ParseError as exc:
        return TallyImportResult(ok=False, errors=1, line_errors=[f"Invalid XML response: {exc}"], raw_snippet=xml_text[:400])

    def _int_tag(tag: str) -> int:
        node = root.find(f".//{tag}")
        if node is None or not (node.text or "").strip():
            return 0
        try:
            return int((node.text or "").strip())
        except ValueError:
            return 0

    created = _int_tag("CREATED")
    altered = _int_tag("ALTERED")
    deleted = _int_tag("DELETED")
    ignored = _int_tag("IGNORED")
    errors = _int_tag("ERRORS")
    exceptions = _int_tag("EXCEPTIONS")
    line_errors = [(n.text or "").strip() for n in root.findall(".//LINEERROR") if (n.text or "").strip()]

    ok = (errors == 0 and exceptions == 0 and not line_errors and (created + altered + deleted) > 0)
    return TallyImportResult(
        ok=ok,
        created=created,
        altered=altered,
        deleted=deleted,
        ignored=ignored,
        errors=errors,
        exceptions=exceptions,
        line_errors=line_errors,
        raw_snippet=xml_text[:400],
    )
