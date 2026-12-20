"""MunimJi v2.1.0 Mandatory Automated Self-Check QA Suite (runs with stdlib + sandbox libs)."""
from __future__ import annotations
import json
import py_compile
import re
import sys
import tempfile
import threading
import unittest
import urllib.error
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "pc_agent" / "src"))

from munimji.paise import to_paise, from_paise_str, format_inr, calc_gst_split, round_off_rupee, financial_year_for_date, chunk_date_range_monthly
from munimji.tally_xml import parse_vouchers_xml, build_import_voucher_xml, parse_import_response, load_udf_registry
from munimji.shards import ShardManager
from munimji.profiles import BusinessProfileEngine
from munimji.staging import StagingGate
from munimji.tdl_scanner import scan_tdl_folder, generate_helper_tdl
from munimji.reports import build_gstr1, export_gstr1_csv, build_trial_balance, build_trading_pnl_bs, build_aging
from munimji.ocr_scanner import parse_bank_csv, parse_purchase_bill_text, extract_text_from_pdf, reconcile_bank_statement
from munimji.printing import render_invoice_pdf, render_statement_pdf, render_thermal_escpos_text
from munimji.api_server import MunimJiService, make_stdlib_server

EXPECTED_21_UDFS = {
    "TDLFREIGHT", "ShGrandTotal", "ShWeightLess", "ShWeightLessT", "itemmarka",
    "Vmeter", "VmeterTotal", "IsMultiMeterDetail", "Lessperkgmaster",
    "despatchthroughName", "despatchtDestName", "BasicShippedBy", "BasicShippedBy1",
    "BasicShippedDEST", "BasicFinalDestination", "EnableDespatchthrough", "EnableDespatchtDest",
    "Citynamestorage", "EIBuyercityname", "TMFldBal", "OTSCustomizedFormat",
}

SAMPLE_TALLY_EXPORT_XML = """<ENVELOPE>
  <BODY><DATA><COLLECTION>
    <VOUCHER>
      <GUID>guid-sales-001</GUID>
      <ALTERID>101</ALTERID>
      <DATE>20261218</DATE>
      <VOUCHERTYPENAME>Sales</VOUCHERTYPENAME>
      <VOUCHERNUMBER>SH/26-27/001</VOUCHERNUMBER>
      <PARTYLEDGERNAME>Acme Spice Traders</PARTYLEDGERNAME>
      <PARTYGSTIN>24ABCDE1234F1Z5</PARTYGSTIN>
      <NARRATION>50 bags Wayanad black pepper</NARRATION>
      <UDF:DESPATCHTDESTNAME.LIST DESC="despatchtDestName"><UDF:DESPATCHTDESTNAME>Surat</UDF:DESPATCHTDESTNAME></UDF:DESPATCHTDESTNAME.LIST>
      <UDF:TDLFREIGHT.LIST DESC="TDLFREIGHT"><UDF:TDLFREIGHT>2500.00</UDF:TDLFREIGHT></UDF:TDLFREIGHT.LIST>
      <ALLLEDGERENTRIES.LIST>
        <LEDGERNAME>Acme Spice Traders</LEDGERNAME>
        <ISDEEMEDPOSITIVE>Yes</ISDEEMEDPOSITIVE>
        <AMOUNT>-105000.00</AMOUNT>
      </ALLLEDGERENTRIES.LIST>
      <ALLLEDGERENTRIES.LIST>
        <LEDGERNAME>CGST Output 2.5%</LEDGERNAME>
        <ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
        <AMOUNT>2500.00</AMOUNT>
      </ALLLEDGERENTRIES.LIST>
      <ALLLEDGERENTRIES.LIST>
        <LEDGERNAME>SGST Output 2.5%</LEDGERNAME>
        <ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
        <AMOUNT>2500.00</AMOUNT>
      </ALLLEDGERENTRIES.LIST>
      <ALLINVENTORYENTRIES.LIST>
        <STOCKITEMNAME>Wayanad Black Pepper 500GL</STOCKITEMNAME>
        <GSTHSNNAME>0904</GSTHSNNAME>
        <BILLEDQTY>200 kg</BILLEDQTY>
        <RATE>500/kg</RATE>
        <ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
        <AMOUNT>100000.00</AMOUNT>
        <UDF:ITEMMARKA.LIST DESC="itemmarka"><UDF:ITEMMARKA>SH-WYD-09</UDF:ITEMMARKA></UDF:ITEMMARKA.LIST>
        <UDF:SHWEIGHTLESS.LIST DESC="ShWeightLess"><UDF:SHWEIGHTLESS>1.25</UDF:SHWEIGHTLESS></UDF:SHWEIGHTLESS.LIST>
        <ACCOUNTINGALLOCATIONS.LIST>
          <LEDGERNAME>Sales - Black Pepper</LEDGERNAME>
          <ISDEEMEDPOSITIVE>No</ISDEEMEDPOSITIVE>
          <AMOUNT>100000.00</AMOUNT>
        </ACCOUNTINGALLOCATIONS.LIST>
      </ALLINVENTORYENTRIES.LIST>
    </VOUCHER>
  </COLLECTION></DATA></BODY>
</ENVELOPE>"""

class MunimJiSelfChecks(unittest.TestCase):
    def test_01_python_syntax_and_json_validity(self):
        py_files = list((ROOT / "pc_agent").rglob("*.py"))
        self.assertGreaterEqual(len(py_files), 10)
        for pf in py_files:
            py_compile.compile(str(pf), doraise=True)
        for jf in list((ROOT / "config").glob("*.json")) + list((ROOT / "firebase").glob("*.json")):
            json.loads(jf.read_text(encoding="utf-8"))

    def test_02_paise_exact_math_and_gst(self):
        self.assertEqual(to_paise("1,23,456.78"), 12345678)
        self.assertEqual(to_paise("500.00 Dr"), -50000)
        self.assertEqual(format_inr(12345678), "₹1,23,456.78")
        # Odd paise GST split preserves cgst + sgst == total exactly
        g = calc_gst_split(100001, 5, inter_state=False)
        self.assertEqual(g["cgst_paise"] + g["sgst_paise"], g["total_tax_paise"])
        self.assertEqual(g["igst_paise"], 0)
        gi = calc_gst_split(100000, 5, inter_state=True)
        self.assertEqual(gi["igst_paise"], 5000)
        rounded, delta = round_off_rupee(105060)
        self.assertEqual((rounded, delta), (105100, 40))
        self.assertEqual(financial_year_for_date("20260331"), "FY2025-26")
        self.assertEqual(financial_year_for_date("20260401"), "FY2026-27")
        # 3-year monthly chunking across FY boundaries
        windows = chunk_date_range_monthly("20240401", "20261220")
        self.assertEqual(len(windows), 33)
        self.assertEqual(windows[0][0], "20240401")
        self.assertEqual(windows[-1][1], "20261220")

    def test_03_xml_multi_step_hierarchy_and_udf_roundtrip(self):
        vchs = parse_vouchers_xml(SAMPLE_TALLY_EXPORT_XML)
        self.assertEqual(len(vchs), 1)
        v = vchs[0]
        # Recovered Sales - Black Pepper from nested ACCOUNTINGALLOCATIONS.LIST!
        sources = {l["ledger_name"]: l["source"] for l in v["ledger_entries"]}
        self.assertEqual(sources["Sales - Black Pepper"], "ACCOUNTINGALLOCATIONS.LIST")
        self.assertTrue(v["is_balanced"])
        self.assertEqual(v["total_paise"], 10500000)
        self.assertEqual(v["custom_udfs"]["despatchtDestName"], "Surat")
        self.assertEqual(v["custom_udfs"]["TDLFREIGHT"], "2500.00")
        self.assertEqual(v["inventory_entries"][0]["custom_udfs"]["itemmarka"], "SH-WYD-09")
        # Round-trip import XML preserves exact UDF spelling
        out_xml = build_import_voucher_xml("Spice House", v)
        self.assertIn("despatchtDestName", out_xml)
        self.assertIn("itemmarka", out_xml)
        self.assertIn("ShWeightLess", out_xml)
        # HTTP 200 LINEERROR trap
        fail = parse_import_response("<RESPONSE><CREATED>0</CREATED><ERRORS>1</ERRORS><LINEERROR>Ledger missing</LINEERROR></RESPONSE>")
        self.assertFalse(fail.ok)
        self.assertEqual(fail.line_errors, ["Ledger missing"])
        ok = parse_import_response("<RESPONSE><CREATED>1</CREATED><ERRORS>0</ERRORS></RESPONSE>")
        self.assertTrue(ok.ok)

    def test_04_udf_registry_and_tdl_scanner_21_fields(self):
        reg = load_udf_registry(ROOT / "config/udf_registry.json")
        self.assertEqual(set(reg.keys()), EXPECTED_21_UDFS)
        self.assertIn("despatchtDestName", reg)
        self.assertIn("EnableDespatchtDest", reg)
        with tempfile.TemporaryDirectory() as td:
            tdp = Path(td)
            (tdp / "spicehouse.txt").write_text(
                "[System: UDF]\n"
                "despatchthroughName : String : 2001\n"
                "despatchtDestName : String : 2002\n"
                "EnableDespatchtDest : Logical : 2003\n",
                encoding="utf-8",
            )
            (tdp / "Dalali.txt").write_text("[System: UDF]\nTDLFREIGHT : Amount : 2100\n", encoding="windows-1252")
            res = scan_tdl_folder(tdp)
            self.assertEqual(res["udf_count"], 4)
            self.assertEqual(res["conflicts"], [])
            helper = generate_helper_tdl(res["udfs"])
            self.assertIn("despatchtDestName", helper)
            # Conflict detection
            (tdp / "conflict.tdl").write_text("[System: UDF]\nTDLFREIGHT : String : 9999\n", encoding="utf-8")
            res2 = scan_tdl_folder(tdp)
            self.assertEqual(len(res2["conflicts"]), 1)

    def test_05_profiles_31_presets_and_hybrid(self):
        with tempfile.TemporaryDirectory() as td:
            sh = ShardManager(td)
            eng = BusinessProfileEngine(sh, ROOT / "config/business_types_config.json")
            listing = eng.list_presets()
            self.assertEqual(listing["preset_count"], 31)
            applied = eng.apply_profile("Spice House", "spice_wholesale_trading", hybrid_modes=["trading", "brokerage", "service"], gstin="24AABCS1234F1Z5")
            self.assertTrue(applied["config"]["is_hybrid"])
            self.assertIn("broker_ledger", applied["config"]["enabled_modules"])

    def test_06_staging_gate_blocks_direct_writes(self):
        with tempfile.TemporaryDirectory() as td:
            sh = ShardManager(td)
            gate = StagingGate(sh)
            vch = parse_vouchers_xml(SAMPLE_TALLY_EXPORT_XML)[0]
            draft = gate.submit_draft("Spice House", vch, submit_for_pc_review=False)
            self.assertEqual(draft["status"], "MOBILE_DRAFT")
            with self.assertRaises(PermissionError):
                gate.confirm_and_push(draft["client_tx_id"], owner_approved=True, backup_confirmed=True, tally_sender=lambda x: "<RESPONSE><CREATED>1</CREATED></RESPONSE>")
            gate.transition(draft["client_tx_id"], "PC_PENDING")
            with self.assertRaises(PermissionError):
                gate.confirm_and_push(draft["client_tx_id"], owner_approved=False, backup_confirmed=True, tally_sender=lambda x: "<RESPONSE><CREATED>1</CREATED></RESPONSE>")
            # Tally LINEERROR keeps status TALLY_ERROR (never TALLY_IMPORTED)
            err_res = gate.confirm_and_push(draft["client_tx_id"], owner_approved=True, backup_confirmed=True, tally_sender=lambda x: "<RESPONSE><ERRORS>1</ERRORS><LINEERROR>Bad ledger</LINEERROR></RESPONSE>")
            self.assertEqual(err_res["status"], "TALLY_ERROR")
            ok_res = gate.confirm_and_push(draft["client_tx_id"], owner_approved=True, backup_confirmed=True, tally_sender=lambda x: "<RESPONSE><CREATED>1</CREATED><ERRORS>0</ERRORS></RESPONSE>")
            self.assertEqual(ok_res["status"], "TALLY_IMPORTED")

    def test_07_reports_gstr1_pnl_bs_tb_and_shards(self):
        with tempfile.TemporaryDirectory() as td:
            sh = ShardManager(td)
            v_sales = parse_vouchers_xml(SAMPLE_TALLY_EXPORT_XML)[0]
            sh.upsert_voucher(v_sales)
            sh.upsert_voucher({
                "guid": "guid-rcpt-001", "date": "20261219", "voucher_type": "Receipt", "voucher_number": "RCPT/1",
                "party_ledger_name": "Acme Spice Traders", "total_paise": 10500000, "dr_total_paise": 10500000, "cr_total_paise": 10500000,
                "ledger_entries": [
                    {"ledger_name": "HDFC Bank", "amount_paise": -10500000},
                    {"ledger_name": "Acme Spice Traders", "amount_paise": 10500000},
                ],
                "inventory_entries": [],
            })
            sh.upsert_ledger({"ledger_name": "Acme Spice Traders", "parent_group": "Sundry Debtors", "city_name_storage": "Surat", "opening_paise": 0, "closing_paise": 0, "tm_fld_bal_paise": 0})
            tb = build_trial_balance(sh)
            self.assertTrue(tb["is_balanced"])
            pnl = build_trading_pnl_bs(sh)
            self.assertTrue(pnl["balance_sheet"]["is_balanced"])
            self.assertEqual(pnl["trading_account"]["sales_paise"], 10000000)
            g1 = build_gstr1(sh, company_state="24")
            self.assertTrue(g1["is_portal_ready"])
            self.assertEqual(len(g1["b2b"]), 1)
            self.assertIn("SH/26-27/001", export_gstr1_csv(g1))
            # Archive FY shard
            arch = sh.archive_shard("FY2026-27")
            self.assertEqual(arch["status"], "archived")
            self.assertEqual(len(arch["sha256"]), 64)
            self.assertTrue(Path(arch["archive_path"]).exists())

    def test_08_ocr_bank_mismatch_brs_and_pdf_print(self):
        good_csv = "Date,Narration,Ref,Debit,Credit,Balance\n2026-12-19,NEFT Acme,UTR1,,105000.00,205000.00\n2026-12-19,NEFT Acme,UTR1,,105000.00,205000.00\n"
        parsed = parse_bank_csv(good_csv)
        self.assertTrue(parsed["is_balanced"])
        self.assertEqual(parsed["duplicates_skipped"], 1)
        # Deliberate ₹1.00 closing-balance mismatch must be caught!
        bad = parse_bank_csv(good_csv, opening_balance_paise=10000000, closing_balance_paise=20499900)
        self.assertFalse(bad["is_balanced"])
        self.assertEqual(bad["mismatch_paise"], 100)
        # Purchase bill parse & duplicate warning
        bill = parse_purchase_bill_text("Tax Invoice\nGSTIN: 32ABCDE1234F1Z5\nInvoice No: SUP/99\nDate: 18/12/2026\nTaxable Value: 50,000.00\nIGST: 2,500.00\nGrand Total: 52,500.00", existing_bill_nos={"SUP/99"})
        self.assertEqual(bill["status"], "PC_PENDING")
        self.assertTrue(bill["duplicate_bill_warning"])
        self.assertTrue(bill["tax_math_ok"])
        # Real PDF generation (A4, A5, 80mm) + pypdf / pdfplumber inspection
        with tempfile.TemporaryDirectory() as td:
            v = parse_vouchers_xml(SAMPLE_TALLY_EXPORT_XML)[0]
            comp = {"company_name": "Spice House", "gstin": "24AABCS1234F1Z5", "state_code": "24"}
            for lay in ("A4", "A5", "80mm"):
                pdf_path = render_invoice_pdf(Path(td) / f"inv_{lay}.pdf", comp, v, layout=lay)
                self.assertGreater(pdf_path.stat().st_size, 500)
                txt = extract_text_from_pdf(pdf_path)
                self.assertIn("SH/26-27/001", txt)
                self.assertIn("Surat", txt)
                self.assertIn("SH-WYD-09", txt)
            stmt_pdf = render_statement_pdf(Path(td) / "stmt.pdf", comp, "Acme Spice Traders", "Surat", [{"date": "20261218", "voucher_type": "Sales", "voucher_number": "SH/26-27/001", "narration": "Pepper", "dr_paise": -10500000, "cr_paise": 0}], 0, 0)
            self.assertIn("TMFldBal", extract_text_from_pdf(stmt_pdf))
            thermal = render_thermal_escpos_text(comp, v)
            self.assertIn("TDLFREIGHT", thermal)

    def test_09_all_11_api_endpoints_live_http(self):
        with tempfile.TemporaryDirectory() as td:
            svc = MunimJiService(td, config_dir=ROOT / "config", tally_sender=lambda x: "<RESPONSE><CREATED>1</CREATED><ERRORS>0</ERRORS></RESPONSE>")
            v = parse_vouchers_xml(SAMPLE_TALLY_EXPORT_XML)[0]
            svc.shards.upsert_voucher(v)
            srv = make_stdlib_server("127.0.0.1", 0, svc)
            port = srv.server_address[1]
            t = threading.Thread(target=srv.serve_forever, daemon=True)
            t.start()
            base = f"http://127.0.0.1:{port}"
            try:
                def get(path):
                    with urllib.request.urlopen(base + path) as r:
                        return r.status, json.loads(r.read().decode())
                def post(path, obj):
                    req = urllib.request.Request(base + path, data=json.dumps(obj).encode(), headers={"Content-Type": "application/json"})
                    try:
                        with urllib.request.urlopen(req) as r:
                            return r.status, json.loads(r.read().decode())
                    except urllib.error.HTTPError as e:
                        return e.code, json.loads(e.read().decode())

                self.assertEqual(get("/health")[0], 200)
                c, d = get("/api/v2/business-profiles")
                self.assertEqual((c, d["preset_count"]), (200, 31))
                c, d = post("/api/v2/business-profiles/apply", {"company_name": "Spice House", "preset_id": "spice_wholesale_trading", "hybrid_modes": ["trading", "brokerage"]})
                self.assertEqual(c, 200)
                c, d = get("/api/v2/tdl/registry")
                self.assertEqual((c, d["count"]), (200, 21))
                tdl_dir = Path(td) / "tdls"
                tdl_dir.mkdir()
                (tdl_dir / "a.tdl").write_text("[System: UDF]\nTDLFREIGHT : Amount : 1001\n", encoding="utf-8")
                self.assertEqual(post("/api/v2/tdl/scan", {"folder": str(tdl_dir)})[0], 200)
                self.assertEqual(get("/api/v2/reports/gstr1")[0], 200)
                self.assertEqual(get("/api/v2/reports/pnl-trading")[0], 200)
                self.assertEqual(get("/api/v2/reports/trial-balance")[0], 200)
                self.assertEqual(post("/api/v2/brs/reconcile", {"account_name": "HDFC Bank", "csv_text": "Date,Narration,Ref,Debit,Credit,Balance\n2026-12-18,Test,1,,100.00,100.00"})[0], 200)
                self.assertEqual(get("/api/v2/shards")[0], 200)
                self.assertEqual(post("/api/v2/shards/archive", {"fy_label": "FY2026-27"})[0], 200)
                c, sub = post("/api/v2/staging/submit", {"company_name": "Spice House", "voucher": v, "submit_for_pc_review": True})
                self.assertEqual(c, 201)
                self.assertEqual(post("/api/v2/staging/confirm", {"client_tx_id": sub["client_tx_id"], "owner_approved": False, "backup_confirmed": True})[0], 403)
                self.assertEqual(post("/api/v2/staging/confirm", {"client_tx_id": sub["client_tx_id"], "owner_approved": True, "backup_confirmed": True})[0], 200)
            finally:
                srv.shutdown()
                srv.server_close()

    def test_10_security_firebase_rules_and_go_structural_check(self):
        rules = (ROOT / "firebase/firestore.rules").read_text(encoding="utf-8")
        self.assertNotIn("allow read, write: if true", rules)
        self.assertIn("allow read, write: if false", rules)
        srules = (ROOT / "firebase/storage.rules").read_text(encoding="utf-8")
        self.assertNotIn("allow read, write: if true", srules)
        # Ensure zero hardcoded private keys or API secrets across codebase
        secret_pat = re.compile(r"(AIza[0-9A-Za-z_-]{35}|" + "BEGIN " + "PRIVATE KEY|ghp_[0-9A-Za-z]{36})")
        for p in ROOT.rglob("*"):
            if p.is_file() and p.suffix in {".py", ".go", ".ts", ".tsx", ".json", ".yml", ".md", ".rules"}:
                txt = p.read_text(encoding="utf-8", errors="ignore")
                self.assertIsNone(secret_pat.search(txt), f"Potential secret in {p}")
        # Basic Go structural check (balanced braces + package header)
        go_files = list((ROOT / "go_agent").rglob("*.go"))
        self.assertGreaterEqual(len(go_files), 10)
        for gf in go_files:
            txt = gf.read_text(encoding="utf-8")
            self.assertRegex(txt, r"(?m)^package\s+\w+", f"Missing package header in {gf}")
            self.assertEqual(txt.count("{"), txt.count("}"), f"Unbalanced braces in {gf}")

if __name__ == "__main__":
    suite = unittest.defaultTestLoader.loadTestsFromTestCase(MunimJiSelfChecks)
    runner = unittest.TextTestRunner(verbosity=2)
    result = runner.run(suite)
    raise SystemExit(0 if result.wasSuccessful() else 1)
