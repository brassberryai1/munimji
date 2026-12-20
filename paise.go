package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// rupeesToPaise converts a float rupee amount into exact int64 paise using half-away-from-zero rounding.
func rupeesToPaise(r float64) int64 {
	if r < 0 {
		return -int64(math.Round(-r * 100.0))
	}
	return int64(math.Round(r * 100.0))
}

func paiseToRupees(p int64) float64 {
	return float64(p) / 100.0
}

// fmtPaiseINR formats exact paise with Indian comma grouping and two decimal places.
func fmtPaiseINR(p int64) string {
	neg := p < 0
	if neg {
		p = -p
	}
	whole := p / 100
	frac := p % 100
	s := strconv.FormatInt(whole, 10)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	if neg {
		return fmt.Sprintf("-₹%s.%02d", s, frac)
	}
	return fmt.Sprintf("₹%s.%02d", s, frac)
}

// gstSplitPaise computes GST in basis points (e.g., 500 bps = 5%, 1800 bps = 18%).
// Returns cgst, sgst, igst in exact paise while keeping cgst + sgst == igst parity.
func gstSplitPaise(taxablePaise int64, rateBps int64, interState bool) (cgst, sgst, igst int64) {
	if taxablePaise == 0 || rateBps == 0 {
		return 0, 0, 0
	}
	// Round half away from zero on basis-point math (taxable * rateBps / 10000).
	neg := taxablePaise < 0
	absTaxable := taxablePaise
	if neg {
		absTaxable = -absTaxable
	}
	totalTax := (absTaxable*rateBps + 5000) / 10000
	if neg {
		totalTax = -totalTax
	}
	if interState {
		return 0, 0, totalTax
	}
	half := totalTax / 2
	rem := totalTax - half*2
	return half, half + rem, 0
}

// balanceCheckPaise checks double-entry balance within a caller-supplied paise tolerance (e.g. 1 paisa).
func balanceCheckPaise(drPaise, crPaise, tolerancePaise int64) (balanced bool, diffPaise int64) {
	diff := drPaise - crPaise
	absDiff := diff
	if absDiff < 0 {
		absDiff = -absDiff
	}
	return absDiff <= tolerancePaise, diff
}
