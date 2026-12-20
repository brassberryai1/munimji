"""MunimJi v2.1.0 financial reporting engine (exact int64 paise arithmetic)."""
from __future__ import annotations
import csv
import io
import re
from collections import defaultdict
from datetime import datetime
from typing import Any

from .paise import from_paise_str, format_inr
from .shards import ShardManager

GSTIN_RE = re.compile(r"^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$")

def _is_interstate(company_state: str, party_gstin: str) -> bool:
    if party_gstin and len(party_gstin) >= 2 and party_gstin[:2].isdigit():
        return party_gstin[:2] != company_state
    return False

def build_gstr1(shards: ShardManager, fy_label: str | None = None, company_state: str = "24") -> dict[str, Any]:
    """Generate GSTR-1 B2B, B2CL, B2CS, CDNR, CDNUR, Exempt, HSN Summary, Doc Summary & validation issues."""
    vouchers = shards.list_vouchers(fy_label=fy_label, limit=1_000_000)
    b2b, b2cl, b2cs, cdnr, cdnur, exempt = [], [], [], [], [], []
    hsn_map: dict[str, dict[str, Any]] = {}
    doc_counts: dict[str, list[str]] = defaultdict(list)
    issues: list[dict[str, str]] = []

    tax_ledger_keywords = {
        "cgst": "cgst_paise",
        "sgst": "sgst_paise",
        "utgst": "sgst_paise",
        "igst": "igst_paise",
    }

    for v in vouchers:
        vtype = v["voucher_type"].lower()
        is_sale = "sales" in vtype
        is_cdn = "credit note" in vtype or "debit note" in vtype
        if not (is_sale or is_cdn):
            continue

        doc_counts[v["voucher_type"]].append(v["voucher_number"])
        gstin = (v.get("party_gstin") or "").strip().upper()
        if gstin and not GSTIN_RE.match(gstin):
            issues.append({
                "voucher_number": v["voucher_number"],
                "severity": "error",
                "message": f"Invalid party GSTIN format: {gstin}",
            })

        cgst = sgst = igst = 0
        taxable = 0
        for le in v["ledger_entries"]:
            lname = le["ledger_name"].lower()
            amt_abs = abs(int(le["amount_paise"]))
            matched_tax = False
            for kw, field in tax_ledger_keywords.items():
                if kw in lname:
                    matched_tax = True
                    if field == "cgst_paise":
                        cgst += amt_abs
                    elif field == "sgst_paise":
                        sgst += amt_abs
                    else:
                        igst += amt_abs
                    break
            if not matched_tax and ("sales" in lname or "export" in lname or "income" in lname):
                taxable += amt_abs

        if taxable == 0:
            taxable = max(0, int(v["total_paise"]) - (cgst + sgst + igst))

        inter = _is_interstate(company_state, gstin) or igst > 0
        if inter and (cgst > 0 or sgst > 0):
            issues.append({
                "voucher_number": v["voucher_number"],
                "severity": "warning",
                "message": "Inter-state supply contains CGST/SGST instead of IGST",
            })
        if not inter and igst > 0:
            issues.append({
                "voucher_number": v["voucher_number"],
                "severity": "warning",
                "message": "Intra-state supply contains IGST instead of CGST/SGST",
            })

        rec = {
            "voucher_number": v["voucher_number"],
            "date": v["date"],
            "party_ledger_name": v["party_ledger_name"],
            "gstin": gstin,
            "pos_state": gstin[:2] if len(gstin) >= 2 and gstin[:2].isdigit() else company_state,
            "taxable_paise": taxable,
            "cgst_paise": cgst,
            "sgst_paise": sgst,
            "igst_paise": igst,
            "invoice_value_paise": int(v["total_paise"]),
            "custom_udfs": v.get("custom_udfs", {}),
        }

        total_tax = cgst + sgst + igst
        if is_cdn:
            if gstin:
                cdnr.append(rec)
            else:
                cdnur.append(rec)
        elif total_tax == 0 and not v.get("custom_udfs", {}).get("is_export"):
            exempt.append(rec)
        elif gstin:
            b2b.append(rec)
        elif inter and int(v["total_paise"]) > 250_000_00:  # > Rs. 2.5L
            b2cl.append(rec)
        else:
            b2cs.append(rec)

        for ie in v.get("inventory_entries", []):
            hsn = (ie.get("hsn_code") or "0904").strip()
            entry = hsn_map.setdefault(hsn, {
                "hsn_code": hsn,
                "taxable_paise": 0,
                "cgst_paise": 0,
                "sgst_paise": 0,
                "igst_paise": 0,
                "item_count": 0,
            })
            line_amt = abs(int(ie.get("amount_paise", 0)))
            entry["taxable_paise"] += line_amt
            entry["item_count"] += 1
            if taxable > 0:
                entry["cgst_paise"] += round(cgst * (line_amt / taxable))
                entry["sgst_paise"] += round(sgst * (line_amt / taxable))
                entry["igst_paise"] += round(igst * (line_amt / taxable))

    doc_summary = [
        {
            "voucher_type": vt,
            "count": len(nums),
            "from_no": min(nums) if nums else "",
            "to_no": max(nums) if nums else "",
        }
        for vt, nums in sorted(doc_counts.items())
    ]

    all_sales = b2b + b2cl + b2cs + exempt
    return {
        "fy": fy_label or "ALL",
        "generated_at": datetime.utcnow().isoformat() + "Z",
        "b2b": b2b,
        "b2cl": b2cl,
        "b2cs": b2cs,
        "cdnr": cdnr,
        "cdnur": cdnur,
        "exempt": exempt,
        "hsn_summary": sorted(hsn_map.values(), key=lambda x: x["hsn_code"]),
        "doc_summary": doc_summary,
        "totals": {
            "taxable_paise": sum(r["taxable_paise"] for r in all_sales),
            "cgst_paise": sum(r["cgst_paise"] for r in all_sales),
            "sgst_paise": sum(r["sgst_paise"] for r in all_sales),
            "igst_paise": sum(r["igst_paise"] for r in all_sales),
            "invoice_value_paise": sum(r["invoice_value_paise"] for r in all_sales),
            "cdn_value_paise": sum(r["invoice_value_paise"] for r in (cdnr + cdnur)),
            "invoice_count": len(all_sales),
        },
        "validation_issues": issues,
        "is_portal_ready": not any(i["severity"] == "error" for i in issues),
    }

def export_gstr1_csv(gstr1: dict[str, Any]) -> str:
    buf = io.StringIO()
    w = csv.writer(buf)
    w.writerow(["Section", "Voucher No", "Date", "Party", "GSTIN", "POS", "Taxable (INR)", "CGST (INR)", "SGST (INR)", "IGST (INR)", "Invoice Value (INR)"])
    for sec in ("b2b", "b2cl", "b2cs", "cdnr", "cdnur", "exempt"):
        for r in gstr1.get(sec, []):
            w.writerow([
                sec.upper(), r["voucher_number"], r["date"], r["party_ledger_name"], r["gstin"], r["pos_state"],
                from_paise_str(r["taxable_paise"]), from_paise_str(r["cgst_paise"]),
                from_paise_str(r["sgst_paise"]), from_paise_str(r["igst_paise"]),
                from_paise_str(r["invoice_value_paise"]),
            ])
    return buf.getvalue()

def _ledger_balances(shards: ShardManager, fy_label: str | None = None) -> dict[str, dict[str, Any]]:
    ledgers_meta = {l["ledger_name"]: l for l in shards.list_ledgers()}
    totals: dict[str, dict[str, Any]] = {}
    for name, lm in ledgers_meta.items():
        totals[name] = {
            "ledger_name": name,
            "parent_group": lm["parent_group"],
            "city_name_storage": lm.get("city_name_storage", ""),
            "opening_paise": int(lm.get("opening_paise", 0)),
            "dr_paise": 0,
            "cr_paise": 0,
            "tm_fld_bal_paise": lm.get("tm_fld_bal_paise"),
        }
    for v in shards.list_vouchers(fy_label=fy_label, limit=1_000_000):
        for le in v["ledger_entries"]:
            lname = le["ledger_name"]
            row = totals.setdefault(lname, {
                "ledger_name": lname,
                "parent_group": _infer_group(lname),
                "city_name_storage": "",
                "opening_paise": 0,
                "dr_paise": 0,
                "cr_paise": 0,
                "tm_fld_bal_paise": None,
            })
            amt = int(le["amount_paise"])
            if amt < 0:
                row["dr_paise"] += abs(amt)
            else:
                row["cr_paise"] += amt
    for row in totals.values():
        # Tally convention: net = opening - dr + cr (Dr negative, Cr positive)
        row["closing_paise"] = row["opening_paise"] - row["dr_paise"] + row["cr_paise"]
        if row["tm_fld_bal_paise"] is not None:
            row["tm_fld_bal_mismatch_paise"] = abs(row["closing_paise"] - int(row["tm_fld_bal_paise"]))
        else:
            row["tm_fld_bal_mismatch_paise"] = 0
    return totals

def _infer_group(name: str) -> str:
    nl = name.lower()
    if "sales" in nl:
        return "Sales Accounts"
    if "purchase" in nl:
        return "Purchase Accounts"
    if any(k in nl for k in ("cgst", "sgst", "igst", "duties", "tax")):
        return "Duties & Taxes"
    if "bank" in nl or "hdfc" in nl or "icici" in nl or "sbi" in nl:
        return "Bank Accounts"
    if "cash" in nl:
        return "Cash-in-Hand"
    if "freight" in nl or "dalali" in nl or "direct exp" in nl:
        return "Direct Expenses"
    if any(k in nl for k in ("salary", "rent", "office", "expense", "discount", "round off", "round-off")):
        return "Indirect Expenses"
    if "capital" in nl:
        return "Capital Account"
    return "Sundry Debtors"

def build_trial_balance(shards: ShardManager, fy_label: str | None = None) -> dict[str, Any]:
    rows = sorted(_ledger_balances(shards, fy_label).values(), key=lambda x: (x["parent_group"], x["ledger_name"]))
    dr_total = sum(abs(r["closing_paise"]) for r in rows if r["closing_paise"] < 0)
    cr_total = sum(r["closing_paise"] for r in rows if r["closing_paise"] > 0)
    return {
        "fy": fy_label or "ALL",
        "rows": rows,
        "debit_total_paise": dr_total,
        "credit_total_paise": cr_total,
        "diff_paise": abs(dr_total - cr_total),
        "is_balanced": abs(dr_total - cr_total) <= 1,
        "tm_fld_bal_alerts": [r for r in rows if r["tm_fld_bal_mismatch_paise"] > 1],
    }

def build_trading_pnl_bs(shards: ShardManager, fy_label: str | None = None, closing_stock_paise: int = 0) -> dict[str, Any]:
    """Build Trading Account -> Profit & Loss Account -> Balance Sheet with accounting invariant checks."""
    bals = list(_ledger_balances(shards, fy_label).values())
    sales = purchases = direct_exp = direct_inc = indirect_exp = indirect_inc = 0
    assets = liabilities = equity = 0

    for r in bals:
        g = r["parent_group"].lower()
        c = r["closing_paise"]  # Dr negative, Cr positive
        if "sales" in g:
            sales += c
        elif "purchase" in g:
            purchases += -c
        elif "direct expense" in g:
            direct_exp += -c
        elif "direct income" in g:
            direct_inc += c
        elif "indirect expense" in g:
            indirect_exp += -c
        elif "indirect income" in g:
            indirect_inc += c
        elif "capital" in g or "equity" in g or "reserve" in g:
            equity += c
        elif any(k in g for k in ("debtor", "bank", "cash", "asset", "loan & adv")):
            assets += -c
        else:
            liabilities += c

    gross_profit = (sales + direct_inc + closing_stock_paise) - (purchases + direct_exp)
    net_profit = gross_profit + indirect_inc - indirect_exp
    bs_assets = assets + closing_stock_paise
    bs_liab_equity = liabilities + equity + net_profit
    return {
        "fy": fy_label or "ALL",
        "trading_account": {
            "sales_paise": sales,
            "direct_income_paise": direct_inc,
            "closing_stock_paise": closing_stock_paise,
            "purchases_paise": purchases,
            "direct_expenses_paise": direct_exp,
            "gross_profit_paise": gross_profit,
            "gross_profit_inr": format_inr(gross_profit),
        },
        "profit_and_loss": {
            "gross_profit_bf_paise": gross_profit,
            "indirect_income_paise": indirect_inc,
            "indirect_expenses_paise": indirect_exp,
            "net_profit_paise": net_profit,
            "net_profit_inr": format_inr(net_profit),
        },
        "balance_sheet": {
            "assets_paise": bs_assets,
            "liabilities_paise": liabilities,
            "equity_paise": equity,
            "current_period_pnl_paise": net_profit,
            "total_liabilities_equity_paise": bs_liab_equity,
            "diff_paise": abs(bs_assets - bs_liab_equity),
            "is_balanced": abs(bs_assets - bs_liab_equity) <= 1,
        },
    }

def build_aging(shards: ShardManager, fy_label: str | None = None, as_of_ymd: str | None = None) -> dict[str, Any]:
    ref_dt = datetime.strptime(as_of_ymd.replace("-", ""), "%Y%m%d") if as_of_ymd else datetime.utcnow()
    buckets = {"0-30": 0, "31-60": 0, "61-90": 0, "90+": 0}
    party_rows = []
    for r in _ledger_balances(shards, fy_label).values():
        if "debtor" in r["parent_group"].lower() and r["closing_paise"] < 0:
            due = abs(r["closing_paise"])
            # Approximate age using latest voucher date for party
            p_vchs = [v["date"] for v in shards.list_vouchers(fy_label=fy_label, limit=5000) if v["party_ledger_name"] == r["ledger_name"]]
            if p_vchs:
                days = max(0, (ref_dt - datetime.strptime(max(p_vchs), "%Y%m%d")).days)
            else:
                days = 0
            bkey = "0-30" if days <= 30 else "31-60" if days <= 60 else "61-90" if days <= 90 else "90+"
            buckets[bkey] += due
            party_rows.append({
                "party": r["ledger_name"],
                "city": r["city_name_storage"],
                "due_paise": due,
                "due_inr": format_inr(due),
                "days": days,
                "bucket": bkey,
            })
    return {"as_of": ref_dt.strftime("%Y%m%d"), "buckets_paise": buckets, "parties": sorted(party_rows, key=lambda x: -x["due_paise"])}
