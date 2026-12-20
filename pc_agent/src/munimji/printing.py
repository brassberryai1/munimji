"""Dual PC/Mobile PDF & ESC/POS printing engine with Spice House UDFs & dark-gold header."""
from __future__ import annotations
from pathlib import Path
from typing import Any

from reportlab.lib import colors
from reportlab.lib.pagesizes import A4, A5, mm
from reportlab.lib.styles import getSampleStyleSheet, ParagraphStyle
from reportlab.lib.units import inch
from reportlab.platypus import SimpleDocTemplate, Paragraph, Spacer, Table, TableStyle

from .paise import format_inr

NAVY = colors.HexColor("#0B1324")
GOLD = colors.HexColor("#C99A2E")
LIGHT_BG = colors.HexColor("#F5F6FA")
BORDER = colors.HexColor("#CBD5E1")

def render_invoice_pdf(out_path: str | Path, company: dict[str, Any], voucher: dict[str, Any], layout: str = "A4") -> Path:
    """Render GST Tax Invoice PDF (A4, A5, or 80mm thermal) honoring OTSCustomizedFormat & Spice House UDFs."""
    out = Path(out_path)
    out.parent.mkdir(parents=True, exist_ok=True)
    if layout.upper() == "A5":
        pagesize = A5
        margin = 18
    elif layout.lower() in {"80mm", "thermal"}:
        pagesize = (80 * mm, 200 * mm)
        margin = 6
    else:
        pagesize = A4
        margin = 28

    doc = SimpleDocTemplate(str(out), pagesize=pagesize, leftMargin=margin, rightMargin=margin, topMargin=margin, bottomMargin=margin)
    styles = getSampleStyleSheet()
    title_style = ParagraphStyle("MJTitle", parent=styles["Heading1"], textColor=GOLD, fontSize=14 if layout != "80mm" else 10, spaceAfter=2)
    sub_style = ParagraphStyle("MJSub", parent=styles["Normal"], textColor=colors.white, fontSize=8)
    body_style = ParagraphStyle("MJBody", parent=styles["Normal"], fontSize=8 if layout != "80mm" else 6.5, leading=11)

    udfs = voucher.get("custom_udfs", {})
    ots_fmt = udfs.get("OTSCustomizedFormat", "STANDARD-A4")

    header_tbl = Table([
        [
            Paragraph(f"<b>{company.get('company_name', 'Company')}</b><br/><font color='#CBD5E1'>GSTIN: {company.get('gstin', 'Configured in Tally')} | State: {company.get('state_code', '24')}</font>", sub_style),
            Paragraph(f"<b>TAX INVOICE</b><br/><font color='#E5BA4E'>Copy: Original | {ots_fmt}</font>", sub_style),
        ]
    ], colWidths=[doc.width * 0.62, doc.width * 0.38])
    header_tbl.setStyle(TableStyle([
        ("BACKGROUND", (0, 0), (-1, -1), NAVY),
        ("TEXTCOLOR", (0, 0), (-1, -1), colors.white),
        ("VALIGN", (0, 0), (-1, -1), "MIDDLE"),
        ("PADDING", (0, 0), (-1, -1), 10),
        ("LINEBELOW", (0, 0), (-1, -1), 2.5, GOLD),
    ]))

    meta_rows = [
        ["Invoice No:", voucher.get("voucher_number", ""), "Date:", voucher.get("date", "")],
        ["Buyer:", voucher.get("party_ledger_name", ""), "Buyer GSTIN:", voucher.get("party_gstin", "")],
        ["Buyer City:", str(udfs.get("EIBuyercityname", "")), "Despatch Thru:", str(udfs.get("despatchthroughName", ""))],
        ["Despatch Dest:", str(udfs.get("despatchtDestName", "")), "Final Dest:", str(udfs.get("BasicFinalDestination", ""))],
    ]
    meta_tbl = Table(meta_rows, colWidths=[doc.width * 0.19, doc.width * 0.31, doc.width * 0.19, doc.width * 0.31])
    meta_tbl.setStyle(TableStyle([
        ("BACKGROUND", (0, 0), (-1, -1), LIGHT_BG),
        ("GRID", (0, 0), (-1, -1), 0.5, BORDER),
        ("FONTNAME", (0, 0), (0, -1), "Helvetica-Bold"),
        ("FONTNAME", (2, 0), (2, -1), "Helvetica-Bold"),
        ("FONTSIZE", (0, 0), (-1, -1), 7.5 if layout != "80mm" else 5.8),
        ("PADDING", (0, 0), (-1, -1), 4),
    ]))

    item_data = [["Item", "HSN", "Marka", "Qty / WtLess", "Rate", "Amount"]]
    for ie in voucher.get("inventory_entries", []):
        iudfs = ie.get("custom_udfs", {})
        wl = iudfs.get("ShWeightLess", "")
        qty_txt = f"{ie.get('billed_qty', '')}" + (f" (Less: {wl})" if wl else "")
        item_data.append([
            ie.get("stock_item_name", ""),
            ie.get("hsn_code", "0904"),
            str(iudfs.get("itemmarka", "")),
            qty_txt,
            str(ie.get("rate", "")),
            format_inr(abs(int(ie.get("amount_paise", 0)))),
        ])
    if len(item_data) == 1:
        item_data.append(["Account Entry", "-", "-", "-", "-", format_inr(int(voucher.get("total_paise", 0)))])

    col_w = [doc.width * 0.28, doc.width * 0.12, doc.width * 0.14, doc.width * 0.16, doc.width * 0.12, doc.width * 0.18]
    item_tbl = Table(item_data, colWidths=col_w, repeatRows=1)
    item_tbl.setStyle(TableStyle([
        ("BACKGROUND", (0, 0), (-1, 0), NAVY),
        ("TEXTCOLOR", (0, 0), (-1, 0), GOLD),
        ("FONTNAME", (0, 0), (-1, 0), "Helvetica-Bold"),
        ("FONTSIZE", (0, 0), (-1, -1), 7.2 if layout != "80mm" else 5.5),
        ("GRID", (0, 0), (-1, -1), 0.5, BORDER),
        ("ALIGN", (5, 1), (5, -1), "RIGHT"),
        ("PADDING", (0, 0), (-1, -1), 4),
    ]))

    udf_summary = (
        f"<b>UDF Summary:</b> Freight (TDLFREIGHT): {udfs.get('TDLFREIGHT', '0')} | "
        f"Weight Less Total (ShWeightLessT): {udfs.get('ShWeightLessT', '0')} | "
        f"Shipped By: {udfs.get('BasicShippedBy', '-')} | "
        f"Custom Grand Total: {format_inr(int(voucher.get('total_paise', 0)))}"
    )

    elems = [
        header_tbl,
        Spacer(1, 8),
        meta_tbl,
        Spacer(1, 8),
        item_tbl,
        Spacer(1, 8),
        Paragraph(udf_summary, body_style),
        Spacer(1, 6),
        Paragraph(f"<b>Total Payable: {format_inr(int(voucher.get('total_paise', 0)))}</b> | Narration: {voucher.get('narration', '-')}", body_style),
        Spacer(1, 10),
        Paragraph("Generated by MunimJi v2.1.0 • Exact int64 Paise Engine • Verify bank & UPI QR on live Tally profile before payment.", ParagraphStyle("Foot", parent=body_style, textColor=colors.grey, fontSize=6.5)),
    ]
    doc.build(elems)
    return out

def render_statement_pdf(out_path: str | Path, company: dict[str, Any], party_name: str, city: str, rows: list[dict[str, Any]], closing_paise: int, tm_fld_bal_paise: int | None = None) -> Path:
    out = Path(out_path)
    out.parent.mkdir(parents=True, exist_ok=True)
    doc = SimpleDocTemplate(str(out), pagesize=A4, leftMargin=28, rightMargin=28, topMargin=28, bottomMargin=28)
    styles = getSampleStyleSheet()
    data = [["Date", "Voucher Type", "Voucher No", "Narration", "Debit", "Credit"]]
    for r in rows:
        data.append([
            r.get("date", ""), r.get("voucher_type", ""), r.get("voucher_number", ""),
            r.get("narration", "")[:40],
            format_inr(abs(r["dr_paise"])) if r.get("dr_paise") else "",
            format_inr(r["cr_paise"]) if r.get("cr_paise") else "",
        ])
    tbl = Table(data, colWidths=[62, 78, 68, 175, 76, 76], repeatRows=1)
    tbl.setStyle(TableStyle([
        ("BACKGROUND", (0, 0), (-1, 0), NAVY),
        ("TEXTCOLOR", (0, 0), (-1, 0), GOLD),
        ("GRID", (0, 0), (-1, -1), 0.5, BORDER),
        ("FONTSIZE", (0, 0), (-1, -1), 7.5),
        ("ALIGN", (4, 1), (5, -1), "RIGHT"),
    ]))
    recon = f"Closing Balance: {format_inr(closing_paise)}"
    if tm_fld_bal_paise is not None:
        diff = abs(closing_paise - tm_fld_bal_paise)
        recon += f" | TMFldBal: {format_inr(tm_fld_bal_paise)} (Diff: {format_inr(diff)})"
    doc.build([
        Paragraph(f"<b>{company.get('company_name', 'Company')} — Ledger Statement</b>", styles["Heading2"]),
        Paragraph(f"Party: {party_name} | City (Citynamestorage): {city}", styles["Normal"]),
        Spacer(1, 8), tbl, Spacer(1, 10),
        Paragraph(f"<b>{recon}</b>", styles["Normal"]),
    ])
    return out

def render_thermal_escpos_text(company: dict[str, Any], voucher: dict[str, Any]) -> str:
    """80mm ESC/POS plain text receipt format for Bluetooth thermal printers on Android/PC."""
    udfs = voucher.get("custom_udfs", {})
    lines = [
        "=" * 42,
        company.get("company_name", "Company").center(42),
        f"GSTIN: {company.get('gstin', '')}".center(42),
        "-" * 42,
        f"Bill: {voucher.get('voucher_number', '')}  Date: {voucher.get('date', '')}",
        f"Party: {voucher.get('party_ledger_name', '')}",
        f"City: {udfs.get('EIBuyercityname', '')}  Thru: {udfs.get('despatchthroughName', '')}",
        f"Dest: {udfs.get('despatchtDestName', '')}",
        "-" * 42,
    ]
    for ie in voucher.get("inventory_entries", []):
        iudfs = ie.get("custom_udfs", {})
        lines.append(f"{ie.get('stock_item_name', '')[:22]:<22} {format_inr(abs(int(ie.get('amount_paise', 0)))):>19}")
        lines.append(f"  Marka:{iudfs.get('itemmarka', '-')} Less:{iudfs.get('ShWeightLess', '0')}")
    lines += [
        "-" * 42,
        f"FREIGHT (TDLFREIGHT): {udfs.get('TDLFREIGHT', '0')}",
        f"TOTAL: {format_inr(int(voucher.get('total_paise', 0)))}",
        "=" * 42,
        "Thank You! Powered by MunimJi v2.1.0".center(42),
    ]
    return "\n".join(lines) + "\n"
