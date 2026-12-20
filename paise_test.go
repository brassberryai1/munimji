package main

import "testing"

func TestPaiseMathAndGSTParity(t *testing.T) {
	if got := rupeesToPaise(308710.00); got != 30871000 {
		t.Fatalf("got %d", got)
	}
	if got := fmtPaiseINR(28608300); got != "₹2,86,083.00" {
		t.Fatalf("got %q", got)
	}
	c, s, i := gstSplitPaise(27246000, 500, false) // 5% on Rs 2,72,460
	if i != 0 || c+s != 1362300 {
		t.Fatalf("intra-state GST wrong: c=%d s=%d i=%d", c, s, i)
	}
	c2, s2, i2 := gstSplitPaise(20240000, 500, true) // 5% IGST on Rs 2,02,400
	if c2 != 0 || s2 != 0 || i2 != 1012000 {
		t.Fatalf("inter-state GST wrong: c=%d s=%d i=%d", c2, s2, i2)
	}
	ok, diff := balanceCheckPaise(100000, 99999, 1)
	if !ok || diff != 1 {
		t.Fatalf("expected balanced within 1 paisa, ok=%v diff=%d", ok, diff)
	}
	okBad, _ := balanceCheckPaise(100000, 99900, 1)
	if okBad {
		t.Fatal("100 paise diff must fail 1-paisa balance check")
	}
}
