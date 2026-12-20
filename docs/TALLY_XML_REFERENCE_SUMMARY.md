# TallyPrime Official XML Reference Summary (from sample-xml.pdf)

Source: TallyPrime Sample XML documentation (last updated August 22, 2025).

## 1. Why Nested `<ACCOUNTINGALLOCATIONS.LIST>` Matters (Phase 0 Fix)

In **Item Invoice** mode (`<PERSISTEDVIEW>Invoice Voucher View</PERSISTEDVIEW>`, `<ISINVOICE>Yes</ISINVOICE>`):
- Top-level `<LEDGERENTRIES.LIST>` holds the Party ledger (`<ISPARTYLEDGER>Yes</ISPARTYLEDGER>`, `<ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>`, negative `<AMOUNT>` on Sales, plus optional `<BILLALLOCATIONS.LIST>` with `Advance` / `Agst Ref` / `New Ref` / `On Account`), packing charges, and tax ledgers.
- Each `<ALLINVENTORYENTRIES.LIST>` holds `<STOCKITEMNAME>`, `<ACTUALQTY>`, `<BILLEDQTY>`, `<RATE>`, `<AMOUNT>`, `<BATCHALLOCATIONS.LIST>` (`Main Location` / `Primary Batch` defaults), and **`<ACCOUNTINGALLOCATIONS.LIST>`** holding the Sales/Purchase ledger entry.
- In **As Voucher** mode (`Accounting Voucher View`, `ISINVOICE=No`), inventory details may sit inside `<INVENTORYALLOCATIONS.LIST>` under the Sales/Purchase ledger entry.
- In **Accounting Invoice** mode (services without stock), omit inventory lists and set `PERSISTEDVIEW=Invoice Voucher View`, `ISINVOICE=Yes`.

## 2. Import Response XML Tags (HTTP 200 Does Not Guarantee Success)

Always parse: `<CREATED>`, `<ALTERED>`, `<DELETED>`, `<LASTVCHID>`, `<LASTMID>`, `<COMBINED>`, `<IGNORED>`, `<ERRORS>`, `<CANCELLED>`, `<VCHNUMBER>`, `<LINEERROR>`, `<STATUS>`. TallyPrime also logs execution stats in `Tally.imp` inside its install folder.

## 3. Master & Voucher Import / Alter / Cancel Patterns

- **Accounting Masters:** `GROUP` (`NAME`, `PARENT`), `LEDGER` (`NAME`, `PARENT`, `MAILINGNAME.LIST`, `ADDRESS.LIST`, `PINCODE`, `COUNTRYNAME`, `LEDSTATENAME`, `EMAIL`, `EMAILCC`, `LEDGERPHONE`, `LEDGERMOBILE`; alter via `<LEDGER NAME="..." Action="Alter">`).
- **Inventory Masters:** `STOCKGROUP`, `UNIT` (simple `ISSIMPLEUNIT=Yes` or compound `ISSIMPLEUNIT=No` with `BASEUNITS`, `ADDITIONALUNITS`, `CONVERSION`), `GODOWN` (default `Main Location`), `STOCKITEM` (`NAME`, `BASEUNITS`, alias `NAME.LIST`, part no `MAILINGNAME.LIST`, `STANDARDPRICELIST.LIST`, `STANDARDCOSTLIST.LIST`, `OPENINGBALANCE`/`OPENINGRATE`/`OPENINGVALUE`).
- **Alter / Cancel Voucher:** `<VOUCHER DATE="01-Apr-2016" TAGNAME="Voucher Number" TAGVALUE="1" Action="Alter" VCHTYPE="Sales">` (use `ACTION="Cancel"` to cancel).
- **Mandatory Rules:** All dates in `YYYYMMDD`; dependent masters must exist first; `Total Dr == Total Cr`.

## 4. Export Request Types

- **Single Object:** `TYPE=OBJECT`, `SUBTYPE=Ledger`, `ID TYPE="Name"`, `<FETCHLIST><FETCH>...</FETCH></FETCHLIST>`.
- **Collection:** `TYPE=COLLECTION`, `ID=List of Ledgers` (with `ISMODIFY="Yes"` and `<ADD>CHILD OF: Bank Accounts</ADD>` + `<NATIVEMETHOD>`).
- **Report Data:** `TYPE=Data`, `ID=DayBook | Trial Balance | List of Accounts | Ledger Vouchers | Ledger Outstandings | Bills Payable | Bills Receivable | Group Outstandings` (`<AccountType>Stock Items</AccountType>` for stock items; `LedgerName`/`GroupName` variables where required; `SVFROMDATE`, `SVTODATE`, `SVEXPORTFORMAT=$$SysName:XML` or `$$SysName:HTML`, `EXPLODEFLAG=Yes`).
- **Inline Custom TDL:** Embed `<TDL><TDLMESSAGE>...</TDLMESSAGE></TDL>` inside `<DESC>` for custom reports/filters (`VchTypeFilter`, `Simple Trial balance`).
- **Note on source PDF typos:** The official PDF pages 12 and 22 contain minor formatting typos in raw snippets (`All Masters< ... lasters` and `Liters` on a Dozen unit); use clean validated XML in production.
