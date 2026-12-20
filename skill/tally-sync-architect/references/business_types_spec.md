# Business Types & Multi-Activity Profile Engine Spec

Load this file whenever implementing company onboarding, feature flags, voucher menus, inventory modes, GST/TDS settings, specialized reports, or invoice print templates.

Machine-readable source of truth: `config/business_types_config.json`.

## 1. Four-Layer Company Profile Schema (Stored in `meta/info.businessProfile`)

Every Tally company synced into Firebase gets an independent `businessProfile` object, allowing one user to manage multiple companies (for example, Spice House under `trading_wholesale_spices` and a property rental HUF under `rental_immovable_property`):

```json
{
  "primaryProfileId": "trading_wholesale_spices",
  "additionalProfileIds": [],
  "hybridMode": false,
  "constitution": "proprietorship",
  "gstCategory": "regular",
  "reg01ActivityTags": ["Wholesale Business", "Warehouse / Depot"],
  "enabledOverrides": { "modules": [], "vouchers": [] },
  "disabledOverrides": { "modules": [], "vouchers": [] }
}
```

### Runtime Feature-Flag Merge Rule

When computing active UI menus, vouchers, modules, reports, and print layouts for a company:

1. Start from `primaryProfileId` arrays in `business_types_config.json`.
2. Union with every profile in `additionalProfileIds` (Hybrid mode: e.g., Manufacturing + Wholesale Trading + Services).
3. Restrict invoice title / ITC / GSTR-1 flags based on `gstCategory` (e.g., Composition switches Tax Invoice to **Bill of Supply** and disables ITC + GSTR-1, switching to CMP-08/GSTR-4 tracker note).
4. Apply user toggles from `enabledOverrides` / `disabledOverrides`.
5. Never delete historical data when switching profiles — switching only toggles menu visibility and defaults.

## 2. Layer 1 - Legal Constitutions (12 Categories, Nov 2026 GST REG-01 Aligned)

Includes Proprietorship, Partnership Firm, HUF, **One Person Company (OPC)** *(separate category effective 1 Nov 2026)*, Private Limited, Public Limited, **LLP** *(designated partner DIN metadata)*, Trust / Charitable Trust, Society / Club / AOP / BOI, Co-operative Society, Government / Local Authority / Statutory Body, and Foreign Company / Foreign LLP.

## 3. Layer 2 - GST Registration Categories (9 Categories)

- **Regular Taxpayer:** Tax Invoice, ITC allowed, GSTR-1 enabled.
- **Composition Scheme (Sec 10):** Bill of Supply, no ITC, no inter-state outward goods flag, CMP-08 / GSTR-4 reminder (note: exact rates/eligibility must be verified with CA).
- **Unregistered / Exempt:** Simple Bill / Invoice, no GST breakup required.
- **Casual / Non-Resident Taxable Person:** Validity start/end date tracker.
- **SEZ Unit / SEZ Developer:** Includes `sez_entity_id` metadata field *(Nov 2026 REG-01 update)*.
- **E-Commerce Operator (incl. Sec 9(5)):** State presence / authorized representative metadata + Sec 9(5) delivery split support.
- **Input Service Distributor (ISD):** ISD distribution voucher/report mode.
- **EOU / STP / EHTP / Bonded Warehouse:** Export/LUT & Bond tracking.
- **TDS / TCS Deductor-Collector (Sec 51 / 52):** Deductor-only tracking.

## 4. Layer 3 - GST REG-01 Nature of Business Activities (20 Tags)

Factory / Manufacturing, Wholesale Business, Retail Business, Warehouse / Depot, Bonded Warehouse, Supplier of Services, Office / Sale Office, Leasing Business, Renting / Leasing of Immovable Property, Renting / Hiring of Motor Vehicles / Vessels / Aircraft, Co-working Space, Health & Fitness Club, Recipient of Goods or Services, EOU / STP / EHTP, Works Contract, SEZ Unit / SEZ Developer, Import / Export (AEO / IEC), Input Service Distributor (ISD), E-Commerce Operator, Others.

*(Includes the expanded Nov 1, 2026 activities from Notification 05/2026-Central Tax: Factory registration details, AEO details, Co-working space, Health & fitness clubs, Renting/leasing of immovable property, Renting/hiring of motor vehicles, vessels, or aircraft.)*

## 5. Layer 4 - 31 Industry Operational Profiles (7 Groups)

| Group | Profile IDs Included | Key Distinguishing Capabilities |
| --- | --- | --- |
| **A. Manufacturing & Production (4)** | `manufacturing_general`, `manufacturing_food_spice_processing`, `manufacturing_textile_garment`, `job_work_processing` | BOM/Recipes, Raw -> WIP -> Finished Goods, Manufacturing Journal, Scrap/Yield, Batch/Expiry, Meter/Shade/Lot, ITC-04 Job Work Challan |
| **B. Trading, Distribution & Wholesale/Retail (7)** | `trading_wholesale_general`, `trading_wholesale_spices` *(Spice House default)*, `trading_retail_pos`, `trading_fmcg_distributor`, `trading_commission_broker_dalali`, `ecommerce_online_seller`, `export_import_exim` | Multi-Godown, Price Levels, 21 Spice House UDFs, Dalali/Brokerage Patti, POS 80mm Barcode/Z-Report, Scheme/Free Qty, TCS Sec 52 recon, Forex/LUT/Shipping Bill |
| **C. Services & Professionals (5)** | `services_general`, `services_it_saas_digital`, `services_professional_firm`, `services_repair_maintenance_amc`, `services_co_working_office` | Inventory hidden by default, SAC codes, Timesheet/Recurring Retainer, Pure Agent reimbursement, TDS 194J/194C, Job Card/AMC, Seat/Cabin deposit billing |
| **D. Real Estate, Rental & Infrastructure (3)** | `rental_immovable_property`, `construction_works_contract`, `real_estate_developer_builder` | Tenant/Unit Rent Roll, Lease Escalation & TDS 194I/194-IB, BoQ/RA Bills/Retention/Site PnL, RERA Escrow Split & Flat Milestone Schedule |
| **E. Transport, Logistics & Hospitality (3)** | `transport_logistics_gta`, `vehicle_equipment_rental`, `hospitality_restaurant_hotel` | LR/Bilty, Vehicle Trip Fuel P&L, GTA RCM/Forward toggle, EV 5%/18% option flag, KOT/Recipe, Aggregator recon, Room Tariff slabs |
| **F. Healthcare, Education & Non-Profit (4)** | `healthcare_pharma_medical`, `healthcare_clinic_hospital_lab`, `education_coaching_institute`, `trust_ngo_society_club` | Drug License/Batch/Expiry/Schedule H, Patient/Doctor payout, Student Fee Dues & Exempt/Taxable split, 80G/12A Donations & Fund Accounting |
| **G. Specialized & Hybrid (5)** | `jewellery_bullion_gems`, `automobile_dealer_workshop`, `agriculture_dairy_farm`, `health_fitness_salon_wellness`, `custom_hybrid_multi_business` | Gross/Net/Fine Wt + Karat + HUID, VIN/Chassis + Job Card, Crop/Dairy FAT-SNF, Gym Membership validity, Multi-profile Hybrid union |

## 6. UI Adaptation Guidelines (Mobile + PC)

- **First-run Company Setup Wizard:** Pick **Business Type** (single or multiple in Hybrid mode) -> **Legal Constitution** -> **GST Category** -> optional **REG-01 Activity Tags**. Pre-select `trading_wholesale_spices` only when importing/linking Spice House (or when user clicks "Spice House Preset").
- **Auto-detect suggestion (non-destructive):** Inspect Tally company vouchers/masters (e.g., Manufacturing Journals -> suggest `manufacturing_general`; zero stock items + SAC ledgers -> suggest `services_general`; `TDLFREIGHT`/`itemmarka` UDFs detected -> suggest `trading_wholesale_spices`) and ask the user to confirm before saving.
- **No bloated clutter:** Hide irrelevant vouchers and reports (e.g., hide BOM/Manufacturing Journal from a Landlord or Consultant) behind an "Enable More Modules" toggle inside Settings.
- **Always editable:** Allow switching profiles or toggling individual modules/vouchers at any time with zero data loss.
