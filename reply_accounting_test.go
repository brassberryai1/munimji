package main

import (
	"math"
	"os"
	"strings"
	"testing"
)

func TestAccountingAllocationsAndAmounts(t *testing.T) {
	cases := []struct {
		file      string
		wantTotal float64
		wantItem  float64
		wantSrc   string
	}{
		{"testdata/sh098_item_invoice_alloc.xml", 286083.00, 272460.00, "party_ledger"},
		{"testdata/purchase_4_negative_item.xml", 212520.00, 202400.00, "party_ledger"},
		{"testdata/sh095_with_charges.xml", 120729.00, 114840.00, "party_ledger"},
	}
	for _, tc := range cases {
		b, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		lr := looseVouchers(string(b))
		if len(lr.Records) != 1 {
			t.Fatalf("%s: want 1 record, got %d", tc.file, len(lr.Records))
		}
		vs, _, _ := buildVouchers(lr.Records)
		v := vs[0]
		if math.Abs(v.Amount-tc.wantTotal) > 0.01 {
			t.Fatalf("%s: amount=%.2f want=%.2f (src=%s)", tc.file, v.Amount, tc.wantTotal, v.AmountSrc)
		}
		if v.AmountSrc != tc.wantSrc {
			t.Fatalf("%s: src=%q want=%q", tc.file, v.AmountSrc, tc.wantSrc)
		}
		if len(v.Items) != 1 || math.Abs(v.Items[0].Amount-tc.wantItem) > 0.01 {
			t.Fatalf("%s: item=%+v want=%.2f", tc.file, v.Items, tc.wantItem)
		}
		var dr, cr float64
		for _, l := range v.Ledgers {
			if l.Dr {
				dr += l.Amount
			} else {
				cr += l.Amount
			}
		}
		if math.Abs(dr-cr) > 0.01 {
			t.Fatalf("%s: unbalanced Dr=%.2f Cr=%.2f ledgers=%+v", tc.file, dr, cr, v.Ledgers)
		}
	}
}

func TestDedupGUIDAndTypeNoCollision(t *testing.T) {
	b, err := os.ReadFile("testdata/cancelled_and_collision.xml")
	if err != nil {
		t.Fatal(err)
	}
	lr := looseVouchers(string(b))
	got := dedupVouchers(lr.Records)
	if len(got) != 3 {
		t.Fatalf("want 3 distinct vouchers (Sales 28, Debit Note 28, Cancelled 99), got %d", len(got))
	}
	if !isExcludedVoucher(got[2]) {
		t.Fatalf("expected voucher 99 to be marked cancelled/excluded")
	}
}

func TestParseTallyImportErrorHTTP200(t *testing.T) {
	b, err := os.ReadFile("testdata/import_error_lineerror.xml")
	if err != nil {
		t.Fatal(err)
	}
	resp := parseTallyImportResponse(string(b))
	if resp.Created != 0 || resp.Errors != 1 || len(resp.LineError) != 1 {
		t.Fatalf("unexpected import response parse: %+v", resp)
	}
	if !strings.Contains(resp.LineError[0], "Voucher totals do not match") {
		t.Fatalf("missing lineerror text: %+v", resp.LineError)
	}
}
