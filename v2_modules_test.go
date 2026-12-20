//go:build !console

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBusinessTypesAndHybridMerge(t *testing.T) {
	cfg, err := loadBusinessTypesConfig()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.IndustryProfiles) != 31 {
		t.Fatalf("want 31 industry profiles, got %d", len(cfg.IndustryProfiles))
	}
	comp := CompanyBusinessProfile{PrimaryProfileID: "services_general", GSTCategory: "composition"}
	res := resolveBusinessProfile(cfg, comp)
	if res.InventoryEnabled || res.ITCAllowed || res.GSTR1Enabled || res.InvoiceTitle != "Bill of Supply" {
		t.Fatalf("composition services resolution wrong: %+v", res)
	}
	hyb := CompanyBusinessProfile{
		PrimaryProfileID:     "trading_wholesale_spices",
		AdditionalProfileIDs: []string{"rental_immovable_property"},
		HybridMode:           true,
		GSTCategory:          "regular",
	}
	resH := resolveBusinessProfile(cfg, hyb)
	joined := strings.Join(resH.Modules, ",")
	if !strings.Contains(joined, "spicehouse_21_udfs") || !strings.Contains(joined, "property_unit_tenant_master") {
		t.Fatalf("hybrid merge missing modules: %s", joined)
	}
}

func TestTDLScannerPreservesLegacyTypos(t *testing.T) {
	dir := t.TempDir()
	sample := "; sample TDL\n[System: UDF]\n  despatchtDestName : String : 1001\n  EnableDespatchtDest : Logical : 1002\n  TDLFREIGHT : Amount : 1003\n"
	if err := os.WriteFile(filepath.Join(dir, "spicehouse.txt"), []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	reg, err := scanTDLFolder(dir)
	if err != nil || len(reg.Conflicts) > 0 || len(reg.UDFs) != 3 {
		t.Fatalf("scan unexpected result: err=%v reg=%+v", err, reg)
	}
	tdlOut := generateSyncUDFExportTDL(reg)
	if !strings.Contains(tdlOut, "despatchtDestName") || !strings.Contains(tdlOut, "EnableDespatchtDest") {
		t.Fatalf("legacy typos altered in generated TDL: %s", tdlOut)
	}
}

func TestBRSCatchesClosingMismatch(t *testing.T) {
	csvData := "Date,Narration,Ref,Debit,Credit,Balance\n2026-12-01,UPI Receipt,UTR1,,1000.00,11000.00\n2026-12-01,UPI Receipt,UTR1,,1000.00,11000.00\n2026-12-02,Freight,UTR2,200.00,,10800.00\n"
	txns, dups, err := parseBankCSV(strings.NewReader(csvData))
	if err != nil || dups != 1 || len(txns) != 2 {
		t.Fatalf("parseBankCSV unexpected: err=%v dups=%d len=%d", err, dups, len(txns))
	}
	// Deliberate Rs 1.00 closing balance mismatch (10801.00 vs 10800.00)
	rep := reconcileBankCheck(1000000, 1080100, txns, nil)
	if rep.Balanced || rep.MismatchAlert == "" {
		t.Fatalf("expected mismatch alert, got %+v", rep)
	}
}
