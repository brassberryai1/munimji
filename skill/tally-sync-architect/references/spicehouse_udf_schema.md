# Spice House TDL and Custom UDF Schema Reference

Load this file whenever reading `.tdl` / `.txt` files, building Tally XML `<FETCH>` or `<IMPORT>` payloads, updating SQLite/Firestore schemas, creating voucher/ledger forms, or editing invoice/ledger print templates.

## Pre-loaded UDF Registry (21 Verified UDF Fields across 6 Files)

Preserve every field name with exact spelling and capitalization. Watch out for intentional/legacy typos inside the original TDL files (noted below).

| TDL Source File | UDF Name | Expected Context / Level | Typical Role & Handling | Critical Spelling Note |
| --- | --- | --- | --- | --- |
| `Dalali.txt` | `TDLFREIGHT` | Voucher (Sales / Purchase) | Freight / brokerage amount or details linked with dalali calculation | Exact uppercase |
| `kamdar1.txt` | `ShGrandTotal` | Voucher | Custom grand total display/storage override | Mixed case `Sh` |
| `kamdar1.txt` | `ShWeightLess` | Voucher / Inventory Entry | Weight deduction / shortage value | Mixed case |
| `kamdar1.txt` | `ShWeightLessT` | Voucher / Inventory Entry | Total weight deduction / shortage aggregate | Trailing `T` |
| `kamdar1.txt` | `itemmarka` | Inventory Entry / Batch / Stock Item | Bag/lot marka (brand/shipping mark) on spice bags | All lowercase |
| `kamdar1.txt` | `Vmeter` | Inventory Entry | Meter / unit measurement value | Leading capital `V` |
| `kamdar1.txt` | `VmeterTotal` | Voucher / Inventory Entry | Total meter value across lines | Leading capital `V` |
| `kamdar1.txt` | `IsMultiMeterDetail` | Voucher / Inventory Entry | Logical flag (Yes/No) enabling multi-meter line breakdown | Logical/Boolean |
| `kamdar1.txt` | `Lessperkgmaster` | Stock Item / Ledger / Master | Default weight-loss per kg rate from master | All lowercase except `L` |
| `spicehouse.txt` | `despatchthroughName` | Voucher | Transport / dispatch carrier name | Exact lowercase `d` |
| `spicehouse.txt` | `despatchtDestName` | Voucher | Dispatch destination name | KEEP extra `t` in `despatcht` |
| `spicehouse.txt` | `BasicShippedBy` | Voucher | Primary shipped-by transporter string | Standard PascalCase |
| `spicehouse.txt` | `BasicShippedBy1` | Voucher | Secondary shipped-by line | Trailing digit `1` |
| `spicehouse.txt` | `BasicShippedDEST` | Voucher | Shipped destination field | Uppercase `DEST` |
| `spicehouse.txt` | `BasicFinalDestination` | Voucher | Final delivery destination | Exact PascalCase |
| `spicehouse.txt` | `EnableDespatchthrough` | Voucher / Config | Logical flag toggling dispatch-through field | Logical/Boolean |
| `spicehouse.txt` | `EnableDespatchtDest` | Voucher / Config | Logical flag toggling dispatch destination | KEEP extra `t` in `Despatcht` |
| `ledgercity.txt` | `Citynamestorage` | Ledger Master | Stored city name on party ledger | Only `C` capitalized |
| `ledgercity.txt` | `EIBuyercityname` | Voucher (E-Invoice / Buyer block) | Buyer city captured on voucher/invoice | `EI` prefix, lowercase `cityname` |
| `closingbalance.txt` | `TMFldBal` | Voucher / Ledger / Report | Stored/captured closing balance snapshot field | Verify read-only vs writeable |
| `New Invoice Plus.txt` | `OTSCustomizedFormat` | Voucher / Print / Company | Invoice format selector flag/string for customized print layout | `OTS` uppercase prefix |

Note: Exact Tally internal UDF storage types (`String`, `Number`, `Amount`, `Date`, `Logical`, `Aggregate`, `Rate`, `Quantity`) and numeric indices must always be verified directly from the `[System: UDF]` block in the user's actual `.tdl`/`.txt` files via the auto-discovery scanner. Do not hardcode guessed UDF index numbers in generated TDL files.

## Auto-Discovery TDL Scanner Requirements

Build `tdl_udf_scanner.py` (or `tdl/scanner.go`) to parse any folder of `.tdl` / `.txt` files automatically:

1. Read each file handling UTF-8, UTF-16, and Windows-1252 encodings (common in older Tally TDL editors).
2. Strip `;` and `/* ... */` comments before parsing, preserving line numbers for error reporting.
3. Extract declarations under `[System: UDF]` matching `<UDFName> : <DataType> : <IndexNumber> [: ...]`.
4. Detect usage across `Storage:`, `Set as:`, `Value:`, `Add: Field:`, `Local: Field:`, and `Aggregate` parent blocks to infer whether each UDF belongs to `Voucher`, `InventoryEntry`, `Ledger`, `StockItem`, `BatchAllocation`, or `Company`.
5. Output `config/udf_registry.json` containing: `name`, `data_type`, `index`, `object_level`, `parent_aggregate`, `source_file`, `source_line`, `xml_tag`, `editable`, `show_in_print`, `show_in_report`.
6. Detect conflicts (duplicate UDF names with different types/indices across files) and halt with a clear warning before overwriting.
7. Generate a **read-only helper TDL** (`tdl_helpers/sync_udf_export.tdl`) exposing a custom XML collection/report endpoint so TallyPrime returns every discovered UDF cleanly even when standard Tally HTTP exports omit custom fields.

## Round-Trip Preservation Rules

- **Export:** Include discovered UDFs inside a dedicated `custom_udfs` JSON object on every voucher, ledger, stock item, and inventory line (never flatten blindly into columns that collide with standard Tally fields).
- **Edit/Write-back:** When updating or creating a voucher from mobile or PC, merge new/edited `custom_udfs` with existing ones so untouched UDFs remain intact.
- **Tally Import XML:** Use `<UDF:<NAME>.LIST>` (with `DESC` and `ISLIST` attributes matching the verified data type from `[System: UDF]`) inside the correct parent XML object (`VOUCHER`, `ALLINVENTORYENTRIES.LIST`, `LEDGER`, `STOCKITEM`).
- **Missing TDL file handling:** If the user updates or adds a new `.tdl`/`.txt` file, re-run the scanner, diff against previous `udf_registry.json`, highlight newly added/removed UDFs, and regenerate `sync_udf_export.tdl`.
