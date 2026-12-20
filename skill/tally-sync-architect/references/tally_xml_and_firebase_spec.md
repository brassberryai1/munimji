# Tally XML, Firebase Spark Tier, OCR, Reports, and Printing Spec

Load this file when implementing or modifying sync logic, Firebase schema/rules, vouchers, GSTR-1, accounting reports, PDF/image scanning, or printing layouts.

## 1. Two-Way Architecture and Safety Gate

```text
TallyPrime (Windows PC, HTTP XML :9000)
   ^  (confirm-gated IMPORT XML + read-only EXPORT XML)
   v
PC Sync Agent (Python FastAPI default / Go optional + Local SQLite + Audit Log)
   ^  (Firebase Admin SDK / HTTPS TLS, delta sync + staging queue listener)
   v
Firebase Spark Free Tier (Firestore + Auth + Storage + Hosting PWA)
   ^  (Firebase Client SDK, offline IndexedDB persistence)
   v
Mobile App (React/Vite/Tailwind PWA + Capacitor Android APK, tested on Samsung Galaxy S26)
```

- **PC Agent never trusts mobile blindly:** All mobile mutations land in `staging_vouchers` with `status: "pending_pc_review"`.
- **Idempotency key:** Every mobile-originated voucher gets a UUID `clientTxId` mapped to Tally's `REMOTEID` / `VCHKEY` on import so network retries never create duplicate vouchers.
- **PC Review Queue checks before approve:** Company name match, voucher date inside active financial year/lock date, Dr == Cr (within 0.01 rounding), ledger/stock existence, GSTIN & state-code check, HSN/SAC check (matching active `businessProfile`), duplicate invoice number warning, UDF type check, and preview of generated Tally XML.
- **Backup checkpoint:** Prompt/trigger a local Tally data directory backup notice and save raw outgoing XML to `logs/xml_audit/YYYY-MM-DD/` before executing any confirmed write or bulk import.

## 2. Full Historical Sync Engine ("Even Old Data")

1. **Discover company bounds:** Export Company list and active company metadata (`NAME`, `GUID`, `STARTINGFROM`, `BOOKSFROM`, `LASTVCHDATE`, `ALTERID`).
2. **Pull masters first:** Groups -> Units -> Godowns -> Cost Centers -> Ledgers (with Opening Balances + `Citynamestorage` + `TMFldBal` + GSTIN) -> Stock Groups -> Stock Items (with HSN, GST%, `Lessperkgmaster`).
3. **Chunked historical voucher backfill:** Split `BOOKSFROM` to `TODAY` into **monthly** (or **quarterly** for sparse data) XML requests. Persist checkpoint per company + period (`sync_state` table in SQLite) so crashes or power cuts resume from the last completed chunk instead of restarting from scratch.
4. **Incremental delta sync:** After initial backfill completes, poll every N minutes (configurable) for records with `ALTERID > last_alter_id`, handling additions, alterations, and deletions (compare `GUID` set periodically or use Tally Edit Log where enabled).
5. **Reconciliation verify:** Compare monthly voucher count + Debit/Credit totals + Trial Balance closing balance between local SQLite and TallyPrime after backfill. Flag any mismatch >= 0.01.

## 3. Firebase Spark (Free Tier) Optimization and Schema

Never burn daily Spark free-tier quotas (50K reads, 20K writes, 1 GiB storage, 10 GiB/month egress).

Suggested collections under `/companies/{companyId}/`:

- `meta/info` (company name, `booksFrom`, last full sync, last delta sync, active FYs, schemaVersion, `udfRegistryHash`, `businessProfile`: primary + additional profiles, constitution, GST category, REG-01 tags, module/voucher overrides)
- `masters/ledgers_{chunk}` or paginated `ledgers/{ledgerId}` (compact JSON docs; use compressed Storage bundles for huge master lists)
- `masters/stock_items/{itemId}`
- `reports_snapshots/{fy}_{reportType}` (pre-computed compressed JSON for Trial Balance, Balance Sheet, P&L, Trading, Income & Expenditure, Outstanding Aging, Monthly Sales/Purchase totals, GSTR-1 summary -> **1 read opens an entire mobile report dashboard!**)
- `vouchers/{voucherGuid}` (only compact searchable index fields in Firestore if history is huge; full multi-year raw archives stored as gzipped monthly JSON chunks in Firebase Storage, loaded on demand and cached in mobile IndexedDB!)
- `staging_vouchers/{clientTxId}` (`pending_pc_review` | `approved` | `syncing` | `synced_to_tally` | `sync_failed` | `rejected`, plus `createdBy`, `payload`, `custom_udfs`, `attachmentPath`, `tallyResponse`)
- `scanned_docs/{docId}` (metadata + Storage path for purchase PDFs/photos and bank statement PDFs/CSVs)
- `sync_audit/{logId}` (timestamp, direction, voucherCount, errors, checksum)

**Security Rules (Non-Negotiable):**

- Enable Firebase Authentication (email/password or Google Sign-In) with an explicit `allowed_users/{uid}` role table (`owner` | `pc_agent` | `viewer`).
- Deny all reads and writes by default (`allow read, write: if false;`).
- Allow `staging_vouchers` creation only by authenticated `owner` role; restrict status transition to `synced_to_tally` to the PC agent (Admin SDK or dedicated `pc_agent` claim).
- Restrict `meta/info` `businessProfile` updates to `owner` or `pc_agent` via explicit rule checks (never open writes).
- Restrict Firebase Storage file types (`application/pdf`, `image/jpeg`, `image/png`, `text/csv`, `application/gzip`, `application/json`) and max file size (10 MB per upload).

## 4. Vouchers, Bank/Cash, GSTR-1, and Full Reports (Profile-Driven)

Common core vouchers + business-type-specific vouchers enabled via `config/business_types_config.json`:

- **Core Accounting Vouchers:** Sales / Bill of Supply, Purchase, Receipt, Payment, Contra, Journal, Debit Note, Credit Note.
- **Extended Trade & Manufacturing Vouchers:** Manufacturing Journal, Stock Journal, Delivery Note, Receipt Note, Sales Order, Purchase Order, Material In / Material Out (Job Work).
- **Business-Specific Modules & Reports:** Dynamically enabled from active `businessProfile` (e.g., BOM/Yield/ITC-04 for Mfg/Job Work; Marka/Weight Less/Dalali/Freight/21 UDFs for Spice House Trading; POS Barcode/Z-Report for Retail; Rent Roll/TDS 194I for Landlord; BoQ/RA Bill/Retention for Construction; LR/Trip Fuel P&L for Transport; KOT/Aggregator recon for Restaurant; Batch/Expiry/Schedule H for Pharma; 80G/12A/Fund/Income & Expenditure for Trust/NGO/Club; Karat/HUID for Jewellery; VIN/Job Card for Auto).

## 5. PDF and Image OCR Scanner (Purchase Bills + Bank Statements)

**Tier 1 (Zero-cost, local, default):**

- Digital PDF text/table extraction via `pdfplumber` / `pypdfium2`
- CSV/XLSX bank statement parser with column auto-mapper (Date, Narration, Chq/Ref, Debit, Credit, Balance)
- Bank-specific preset templates (HDFC, ICICI, SBI, Axis, Kotak, generic)

**Tier 2 (Scanned PDFs / Camera photos):**

- Local OCR (`Tesseract` via `pytesseract` + OpenCV deskew/threshold preprocessing)
- Optional user-enabled free-tier Gemini Vision API fallback (strictly opt-in via API key in `.env`)

**Validation rules:**

- Purchase Bill: extract Supplier, GSTIN, Bill No, Date, Items (HSN/SAC, Qty, Rate, Amount), Taxable, CGST/SGST/IGST, Round-off, Total; fuzzy-match Tally party & stock items; require human review before queueing.
- Bank Statement: verify `Opening + Credits - Debits == Closing` (flag mismatch >= 0.01), deduplicate transactions via SHA-256 hash (`date|amount|ref|normalized_narration`), and auto-suggest ledger mappings.

## 6. Dual Printing Engine (PC + Mobile)

- **Invoice & Business Layouts:** Driven by active `businessProfile.print_templates` + GST category (`Tax Invoice` vs `Bill of Supply` vs `ISD Invoice` vs `Export Commercial Invoice` vs `80G Donation Receipt` vs `Rent Receipt` vs `LR/Bilty` vs `Job Card` vs `80mm/58mm Thermal`), honoring `OTSCustomizedFormat` layout flags, dynamic UPI QR code, bank details, HSN/SAC tax breakup table, copy label (Original / Duplicate / Triplicate), and Spice House UDF block where enabled.
- **Report PDFs:** Clean paginated HTML/WeasyPrint or ReportLab templates with repeated table headers, page numbers, company header/GSTIN, date range, and totals row.
- **PC print:** Direct OS print dialog / default printer selection + Save PDF.
- **Mobile print:** Native Android Share / Print Service, one-tap WhatsApp/Email PDF share, and optional Bluetooth ESC/POS thermal printer support.
