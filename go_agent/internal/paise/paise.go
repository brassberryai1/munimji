// Package paise provides exact int64 paise arithmetic (1 INR = 100 paise) eliminating float drift.
package paise

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParsePaise converts a rupee string (with optional commas, Dr/Cr suffix, or parentheses) into int64 paise.
func ParsePaise(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || s == "-" || s == "NA" {
		return 0, nil
	}
	neg := false
	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		neg = true
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	upper := strings.ToUpper(s)
	if strings.HasSuffix(upper, "DR") {
		neg = true
		s = strings.TrimSpace(s[:len(s)-2])
	} else if strings.HasSuffix(upper, "CR") {
		s = strings.TrimSpace(s[:len(s)-2])
	}
	replacer := strings.NewReplacer("₹", "", "INR", "", "Rs.", "", "Rs", "", ",", "")
	s = strings.TrimSpace(replacer.Replace(s))
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		neg = !neg
		s = s[1:]
	} else if strings.HasPrefix(s, "+") {
		s = s[1:]
	}
	parts := strings.Split(s, ".")
	if len(parts) > 2 {
		return 0, fmt.Errorf("invalid rupee amount: %q", raw)
	}
	rupees, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid rupee integer part in %q: %w", raw, err)
	}
	var p int64
	if len(parts) == 2 {
		frac := parts[1]
		if len(frac) == 1 {
			frac += "0"
		} else if len(frac) > 2 {
			third := frac[2] - '0'
			frac = frac[:2]
			val, err := strconv.ParseInt(frac, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("invalid fractional paise in %q: %w", raw, err)
			}
			if third >= 5 {
				val++
			}
			p = val
		}
		if len(parts[1]) <= 2 {
			val, err := strconv.ParseInt(frac, 10, 64)
			if err != nil {
				return 0, fmt.Errorf("invalid fractional paise in %q: %w", raw, err)
			}
			p = val
		}
	}
	total := rupees*100 + p
	if neg {
		total = -total
	}
	return total, nil
}

// FormatPlain returns a plain decimal string like "12345.67" or "-45.00".
func FormatPlain(p int64) string {
	neg := p < 0
	ap := p
	if neg {
		ap = -ap
	}
	out := fmt.Sprintf("%d.%02d", ap/100, ap%100)
	if neg {
		return "-" + out
	}
	return out
}

// FormatINR formats int64 paise using the Indian numbering system (e.g. ₹12,34,567.89).
func FormatINR(p int64) string {
	neg := p < 0
	ap := p
	if neg {
		ap = -ap
	}
	rupees := strconv.FormatInt(ap/100, 10)
	rem := ap % 100
	if len(rupees) > 3 {
		last3 := rupees[len(rupees)-3:]
		rest := rupees[:len(rupees)-3]
		var groups []string
		for len(rest) > 2 {
			groups = append([]string{rest[len(rest)-2:]}, groups...)
			rest = rest[:len(rest)-2]
		}
		if rest != "" {
			groups = append([]string{rest}, groups...)
		}
		rupees = strings.Join(groups, ",") + "," + last3
	}
	if neg {
		return fmt.Sprintf("-₹%s.%02d", rupees, rem)
	}
	return fmt.Sprintf("₹%s.%02d", rupees, rem)
}

// SplitGST splits tax exactly in paise so CGST + SGST == total tax.
func SplitGST(taxablePaise int64, ratePct float64, interState bool) (cgst, sgst, igst int64) {
	total := int64(math.Round(float64(taxablePaise) * ratePct / 100.0))
	if interState {
		return 0, 0, total
	}
	cgst = total / 2
	sgst = total - cgst
	return cgst, sgst, 0
}

// FinancialYearForDate maps YYYYMMDD to Indian FY label (e.g. "FY2026-27").
func FinancialYearForDate(ymd string) string {
	c := strings.ReplaceAll(strings.TrimSpace(ymd), "-", "")
	if len(c) != 8 {
		return ""
	}
	yr, err := strconv.Atoi(c[:4])
	if err != nil {
		return ""
	}
	mo, err := strconv.Atoi(c[4:6])
	if err != nil {
		return ""
	}
	startYr := yr
	if mo < 4 {
		startYr = yr - 1
	}
	return fmt.Sprintf("FY%04d-%02d", startYr, (startYr+1)%100)
}
