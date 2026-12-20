"""Exact integer paise arithmetic (1 INR = 100 paise) eliminating float drift."""
from __future__ import annotations
from decimal import Decimal, InvalidOperation, ROUND_HALF_UP
from typing import Union

AmountLike = Union[int, float, str, Decimal, None]

def to_paise(value: AmountLike) -> int:
    """Parse rupee input (string, Decimal, float, or already-cleaned currency) into exact integer paise."""
    if value is None:
        return 0
    if isinstance(value, bool):
        raise ValueError("Boolean is not a valid monetary amount")
    if isinstance(value, int):
        return value * 100
    if isinstance(value, Decimal):
        d = value
    else:
        raw = str(value).strip()
        if not raw or raw in {"-", "—", "NA", "N/A"}:
            return 0
        # Handle Dr/Cr suffix or parentheses for negatives
        neg = False
        if raw.startswith("(") and raw.endswith(")"):
            neg = True
            raw = raw[1:-1].strip()
        upper = raw.upper()
        if upper.endswith("DR"):
            neg = True
            raw = raw[:-2].strip()
        elif upper.endswith("CR"):
            raw = raw[:-2].strip()
        raw = raw.replace("₹", "").replace("INR", "").replace("Rs.", "").replace("Rs", "").replace(",", "").strip()
        if not raw:
            return 0
        try:
            d = Decimal(raw)
        except InvalidOperation as exc:
            raise ValueError(f"Invalid rupee amount: {value!r}") from exc
        if neg and d > 0:
            d = -d
    return int((d * Decimal(100)).quantize(Decimal("1"), rounding=ROUND_HALF_UP))

def from_paise_str(paise: int, sign_suffix: bool = False) -> str:
    """Format exact int paise as plain decimal string e.g. '12345.67' or Tally-style suffix."""
    p = int(paise)
    neg = p < 0
    ap = abs(p)
    rupees, rem = divmod(ap, 100)
    base = f"{rupees}.{rem:02d}"
    if sign_suffix:
        return f"{base} Dr" if neg else f"{base} Cr"
    return f"-{base}" if neg else base

def format_inr(paise: int, symbol: str = "₹") -> str:
    """Format integer paise in Indian numbering system (e.g., ₹12,34,567.89)."""
    p = int(paise)
    neg = p < 0
    rupees, rem = divmod(abs(p), 100)
    s = str(rupees)
    if len(s) > 3:
        last3 = s[-3:]
        rest = s[:-3]
        groups = []
        while len(rest) > 2:
            groups.insert(0, rest[-2:])
            rest = rest[:-2]
        if rest:
            groups.insert(0, rest)
        formatted_int = ",".join(groups) + "," + last3
    else:
        formatted_int = s
    prefix = f"-{symbol}" if neg else symbol
    return f"{prefix}{formatted_int}.{rem:02d}"

def calc_gst_split(taxable_paise: int, rate_pct: float | Decimal | str, inter_state: bool) -> dict[str, int]:
    """Compute exact CGST/SGST or IGST in paise with zero rounding discrepancy."""
    taxable = int(taxable_paise)
    rate = Decimal(str(rate_pct))
    total_tax = int((Decimal(taxable) * rate / Decimal(100)).quantize(Decimal("1"), rounding=ROUND_HALF_UP))
    if inter_state:
        return {"cgst_paise": 0, "sgst_paise": 0, "igst_paise": total_tax, "total_tax_paise": total_tax}
    cgst = total_tax // 2
    sgst = total_tax - cgst  # guarantees cgst + sgst == total_tax exactly
    return {"cgst_paise": cgst, "sgst_paise": sgst, "igst_paise": 0, "total_tax_paise": total_tax}

def round_off_rupee(total_paise: int) -> tuple[int, int]:
    """Round total paise to nearest rupee. Returns (rounded_total_paise, round_off_delta_paise)."""
    t = int(total_paise)
    sign = -1 if t < 0 else 1
    at = abs(t)
    rupees, rem = divmod(at, 100)
    if rem >= 50:
        rupees += 1
    rounded = sign * rupees * 100
    return rounded, rounded - t

def financial_year_for_date(yyyymmdd: str) -> str:
    """Return Indian FY label (e.g., 'FY2026-27') for a YYYYMMDD or YYYY-MM-DD date."""
    clean = yyyymmdd.replace("-", "").strip()
    if len(clean) != 8 or not clean.isdigit():
        raise ValueError(f"Expected YYYYMMDD date, got {yyyymmdd!r}")
    year = int(clean[:4])
    month = int(clean[4:6])
    start_year = year if month >= 4 else year - 1
    return f"FY{start_year}-{str(start_year + 1)[-2:]}"

def fy_date_bounds(fy_label: str) -> tuple[str, str]:
    """Return (start_yyyymmdd, end_yyyymmdd) for 'FY2025-26'."""
    norm = fy_label.upper().replace("FY", "").strip()
    start_year = int(norm.split("-")[0])
    return f"{start_year}0401", f"{start_year + 1}0331"

def chunk_date_range_monthly(start_yyyymmdd: str, end_yyyymmdd: str) -> list[tuple[str, str]]:
    """Split a multi-year Tally date range into calendar-month windows to prevent Tally freezes."""
    import calendar
    s = start_yyyymmdd.replace("-", "")
    e = end_yyyymmdd.replace("-", "")
    sy, sm, sd = int(s[:4]), int(s[4:6]), int(s[6:8])
    ey, em, ed = int(e[:4]), int(e[4:6]), int(e[6:8])
    windows: list[tuple[str, str]] = []
    y, m = sy, sm
    while (y, m) <= (ey, em):
        last_day = calendar.monthrange(y, m)[1]
        ws = f"{y:04d}{m:02d}{sd if (y, m) == (sy, sm) else 1:02d}"
        we = f"{y:04d}{m:02d}{ed if (y, m) == (ey, em) else last_day:02d}"
        windows.append((ws, we))
        m += 1
        if m > 12:
            m = 1
            y += 1
    return windows
