"""Zero-cost local OCR / PDF / CSV parser for Purchase Bills & Bank Statements + BRS engine."""
from __future__ import annotations
import csv
import hashlib
import io
import re
from pathlib import Path
from typing import Any

from .paise import to_paise, from_paise_str
from .shards import ShardManager

GSTIN_FIND = re.compile(r"\b[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]\b")
INV_NO_FIND = re.compile(r"(?:Invoice|Bill)\s*(?:No|#|Number)[:\s-]*([A-Za-z0-9/-]+)", re.IGNORECASE)
DATE_FIND = re.compile(r"\b(\d{2}[/-]\d{2}[/-]\d{4}|\d{4}-\d{2}-\d{2})\b")

def tx_fingerprint(tx_date: str, debit_paise: int, credit_paise: int, ref_no: str, narration: str) -> str:
    norm_narr = re.sub(r"\s+", " ", (narration or "").strip().lower())
    raw = f"{tx_date.replace('-', '')}|{debit_paise}|{credit_paise}|{(ref_no or '').strip().lower()}|{norm_narr}"
    return hashlib.sha256(raw.encode("utf-8")).hexdigest()

def parse_bank_csv(csv_text: str, opening_balance_paise: int | None = None, closing_balance_paise: int | None = None) -> dict[str, Any]:
    """Parse HDFC/ICICI/SBI/Axis/Kotak/generic CSV bank statement with exact Opening + Cr - Dr == Closing check."""
    reader = csv.DictReader(io.StringIO(csv_text.strip()))
    txns: list[dict[str, Any]] = []
    seen_hashes: set[str] = set()
    duplicates = 0
    total_dr = 0
    total_cr = 0
    first_bal = None
    last_bal = None

    def _pick(row: dict[str, Any], keys: tuple[str, ...]) -> str:
        low_map = {k.strip().lower(): (v or "").strip() for k, v in row.items() if k}
        for key in keys:
            for lk, val in low_map.items():
                if key in lk:
                    return val
        return ""

    for row in reader:
        dt = _pick(row, ("date",))
        narr = _pick(row, ("narration", "description", "particular", "remark"))
        ref = _pick(row, ("ref", "chq", "cheque", "utr"))
        dr_s = _pick(row, ("debit", "withdrawal", "dr"))
        cr_s = _pick(row, ("credit", "deposit", "cr"))
        bal_s = _pick(row, ("balance", "closing"))
        dr = abs(to_paise(dr_s)) if dr_s else 0
        cr = abs(to_paise(cr_s)) if cr_s else 0
        bal = to_paise(bal_s) if bal_s else 0
        if first_bal is None and bal_s:
            # Back-compute opening balance before first row
            first_bal = bal - cr + dr
        if bal_s:
            last_bal = bal
        if not dt and dr == 0 and cr == 0:
            continue
        h = tx_fingerprint(dt, dr, cr, ref, narr)
        if h in seen_hashes:
            duplicates += 1
            continue
        seen_hashes.add(h)
        total_dr += dr
        total_cr += cr
        txns.append({
            "tx_hash": h,
            "tx_date": dt.replace("-", "").replace("/", ""),
            "narration": narr,
            "ref_no": ref,
            "debit_paise": dr,
            "credit_paise": cr,
            "balance_paise": bal,
        })

    open_p = opening_balance_paise if opening_balance_paise is not None else (first_bal or 0)
    close_p = closing_balance_paise if closing_balance_paise is not None else (last_bal or 0)
    expected_close = open_p + total_cr - total_dr
    mismatch_paise = expected_close - close_p
    is_reconciled = abs(mismatch_paise) <= 1  # <= Rs. 0.01 rounding tolerance

    return {
        "transactions": txns,
        "count": len(txns),
        "duplicates_skipped": duplicates,
        "opening_paise": open_p,
        "total_credits_paise": total_cr,
        "total_debits_paise": total_dr,
        "expected_closing_paise": expected_close,
        "reported_closing_paise": close_p,
        "mismatch_paise": mismatch_paise,
        "is_balanced": is_reconciled,
        "warning": "" if is_reconciled else f"Bank closing balance mismatch: expected {from_paise_str(expected_close)}, reported {from_paise_str(close_p)}",
    }

def extract_text_from_pdf(pdf_path: str | Path) -> str:
    """Tier-1 local zero-cost PDF extraction using pdfplumber (falls back to pypdf)."""
    p = Path(pdf_path)
    try:
        import pdfplumber  # type: ignore
        with pdfplumber.open(str(p)) as pdf:
            return "\n".join((page.extract_text() or "") for page in pdf.pages)
    except Exception:
        from pypdf import PdfReader  # type: ignore
        reader = PdfReader(str(p))
        return "\n".join((page.extract_text() or "") for page in reader.pages)

def parse_purchase_bill_text(text: str, existing_bill_nos: set[str] | None = None) -> dict[str, Any]:
    """Extract structured Purchase Bill fields with confidence scores for PC_PENDING review."""
    gstins = GSTIN_FIND.findall(text.upper())
    inv_match = INV_NO_FIND.search(text)
    date_match = DATE_FIND.search(text)

    def _find_amt(label: str) -> int:
        m = re.search(rf"{label}[:\s₹Rs.]*([0-9,]+(?:\.\d{{1,2}})?)", text, re.IGNORECASE)
        return to_paise(m.group(1)) if m else 0

    taxable = _find_amt("Taxable(?:\s+Value|\s+Amount)?")
    cgst = _find_amt("CGST")
    sgst = _find_amt("SGST")
    igst = _find_amt("IGST")
    grand_total = _find_amt("(?:Grand\s+)?Total(?:\s+Amount)?")
    inv_no = inv_match.group(1).strip() if inv_match else ""
    duplicate_warning = bool(inv_no and existing_bill_nos and inv_no in existing_bill_nos)

    calc_total = taxable + cgst + sgst + igst
    total_ok = (grand_total == 0) or (abs(calc_total - grand_total) <= 100)  # <= Rs. 1 round-off

    return {
        "status": "PC_PENDING",
        "supplier_gstin": gstins[0] if gstins else "",
        "bill_number": inv_no,
        "bill_date": date_match.group(1) if date_match else "",
        "taxable_paise": taxable,
        "cgst_paise": cgst,
        "sgst_paise": sgst,
        "igst_paise": igst,
        "grand_total_paise": grand_total or calc_total,
        "duplicate_bill_warning": duplicate_warning,
        "tax_math_ok": total_ok,
        "confidence": {
            "supplier_gstin": 0.96 if gstins else 0.0,
            "bill_number": 0.92 if inv_no else 0.0,
            "bill_date": 0.90 if date_match else 0.0,
            "tax_breakup": 0.95 if (taxable > 0 and total_ok) else 0.45,
        },
        "requires_human_review": True,
    }

def reconcile_bank_statement(shards: ShardManager, account_name: str, bank_txns: list[dict[str, Any]], fy_label: str | None = None) -> dict[str, Any]:
    """Match imported bank transactions against Tally bank vouchers for BRS reconciliation."""
    vouchers = shards.list_vouchers(fy_label=fy_label, limit=1_000_000)
    bank_vch_rows = []
    for v in vouchers:
        for le in v["ledger_entries"]:
            if le["ledger_name"].strip().lower() == account_name.strip().lower():
                bank_vch_rows.append({
                    "guid": v["guid"],
                    "date": v["date"],
                    "voucher_number": v["voucher_number"],
                    "party": v["party_ledger_name"],
                    "amount_paise": int(le["amount_paise"]),  # Dr (deposit) < 0, Cr (payment) > 0
                    "matched": False,
                })

    matched = []
    unmatched_bank = []
    for bt in bank_txns:
        net_delta = int(bt["credit_paise"]) - int(bt["debit_paise"])  # positive=inflow
        hit = None
        for bv in bank_vch_rows:
            if bv["matched"]:
                continue
            # Tally: deposit is Dr (negative), payment is Cr (positive)
            if -bv["amount_paise"] == net_delta:
                hit = bv
                break
        if hit:
            hit["matched"] = True
            matched.append({"tx_hash": bt["tx_hash"], "bank_date": bt["tx_date"], "narration": bt["narration"], "voucher_guid": hit["guid"], "voucher_number": hit["voucher_number"], "amount_paise": abs(net_delta)})
        else:
            unmatched_bank.append(bt)

    unmatched_tally = [bv for bv in bank_vch_rows if not bv["matched"]]
    with shards._connect(shards.meta_path) as conn:
        for m in matched:
            conn.execute("""
                INSERT OR REPLACE INTO bank_transactions (tx_hash, account_name, tx_date, narration, ref_no, debit_paise, credit_paise, balance_paise, matched_voucher_guid, status)
                VALUES (?,?,?,?,?,?,?,?,?,?)
            """, (m["tx_hash"], account_name, m["bank_date"], m["narration"], "", 0, m["amount_paise"], 0, m["voucher_guid"], "matched"))
        for ub in unmatched_bank:
            conn.execute("""
                INSERT OR REPLACE INTO bank_transactions (tx_hash, account_name, tx_date, narration, ref_no, debit_paise, credit_paise, balance_paise, matched_voucher_guid, status)
                VALUES (?,?,?,?,?,?,?,?,?,?)
            """, (ub["tx_hash"], account_name, ub["tx_date"], ub["narration"], ub.get("ref_no", ""), ub["debit_paise"], ub["credit_paise"], ub.get("balance_paise", 0), "", "unmatched"))

    return {
        "account_name": account_name,
        "matched_count": len(matched),
        "unmatched_bank_count": len(unmatched_bank),
        "unmatched_tally_count": len(unmatched_tally),
        "matched": matched,
        "unmatched_bank": unmatched_bank,
        "unmatched_tally": unmatched_tally,
    }
