//go:build !console

package main

import (
	"math"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type GSTR1Row struct {
	InvoiceNo    string `json:"invoice_no"`
	DateISO      string `json:"date_iso"`
	Party        string `json:"party"`
	PartyGSTIN   string `json:"party_gstin,omitempty"`
	Section      string `json:"section"`
	TaxablePaise int64  `json:"taxable_paise"`
	CGSTPaise    int64  `json:"cgst_paise"`
	SGSTPaise    int64  `json:"sgst_paise"`
	IGSTPaise    int64  `json:"igst_paise"`
	TotalPaise   int64  `json:"total_paise"`
	Taxable      string `json:"taxable"`
	CGST         string `json:"cgst"`
	SGST         string `json:"sgst"`
	IGST         string `json:"igst"`
	Total        string `json:"total"`
}

type GSTR1HSNRow struct {
	HSN          string `json:"hsn"`
	Qty          string `json:"qty"`
	TaxablePaise int64  `json:"taxable_paise"`
	CGSTPaise    int64  `json:"cgst_paise"`
	SGSTPaise    int64  `json:"sgst_paise"`
	IGSTPaise    int64  `json:"igst_paise"`
	Taxable      string `json:"taxable"`
}

type GSTR1Report struct {
	Period        string        `json:"period"`
	B2B           []GSTR1Row    `json:"b2b"`
	B2CL          []GSTR1Row    `json:"b2cl"`
	B2CS          []GSTR1Row    `json:"b2cs"`
	CDNR          []GSTR1Row    `json:"cdnr"`
	CDNUR         []GSTR1Row    `json:"cdnur"`
	Exempt        []GSTR1Row    `json:"exempt"`
	HSNSummary    []GSTR1HSNRow `json:"hsn_summary"`
	Warnings      []string      `json:"warnings,omitempty"`
	VoucherCount  int           `json:"voucher_count"`
	SkippedCount  int           `json:"skipped_cancelled_optional"`
	TotalTaxable  string        `json:"total_taxable"`
	TotalTax      string        `json:"total_tax"`
	TotalInvoice  string        `json:"total_invoice"`
	StatutoryNote string        `json:"statutory_note"`
}

var reGSTINFormat = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

func computeGSTR1(vs []VoucherFull, fromISO, toISO, sellerStateCode string) GSTR1Report {
	rep := GSTR1Report{
		Period:        strings.TrimSpace(fromISO) + " to " + strings.TrimSpace(toISO),
		B2B:           []GSTR1Row{},
		B2CL:          []GSTR1Row{},
		B2CS:          []GSTR1Row{},
		CDNR:          []GSTR1Row{},
		CDNUR:         []GSTR1Row{},
		Exempt:        []GSTR1Row{},
		HSNSummary:    []GSTR1HSNRow{},
		StatutoryNote: "Prepare and verify against GSTR-1 portal JSON rules and CA advice before filing; Composition taxpayers do not file GSTR-1.",
	}
	hsnMap := map[string]*GSTR1HSNRow{}
	hsnQty := map[string]float64{}
	var totTaxable, totTax, totInv int64

	for _, v := range vs {
		if fromISO != "" && v.DateISO < fromISO {
			continue
		}
		if toISO != "" && v.DateISO > toISO {
			continue
		}
		if v.IsCancelled || v.IsOptional || v.IsDeleted {
			rep.SkippedCount++
			continue
		}
		vt := strings.ToLower(strings.TrimSpace(v.Type))
		isSale := strings.Contains(vt, "sale") || strings.Contains(vt, "invoice")
		isCN := strings.Contains(vt, "credit note")
		if !isSale && !isCN {
			continue
		}
		rep.VoucherCount++
		gstin := strings.ToUpper(strings.TrimSpace(v.Fields["Party GSTIN"]))
		if gstin != "" && !reGSTINFormat.MatchString(gstin) {
			rep.Warnings = append(rep.Warnings, v.No+": invalid GSTIN format "+gstin)
		}
		var cgstP, sgstP, igstP, itemP int64
		for _, l := range v.Ledgers {
			up := strings.ToUpper(l.Name)
			lp := rupeesToPaise(math.Abs(l.Amount))
			switch {
			case strings.Contains(up, "CGST"):
				cgstP += lp
			case strings.Contains(up, "SGST") || strings.Contains(up, "UTGST"):
				sgstP += lp
			case strings.Contains(up, "IGST"):
				igstP += lp
			}
		}
		for _, it := range v.Items {
			ip := rupeesToPaise(math.Abs(it.Amount))
			itemP += ip
			hsn := strings.TrimSpace(it.HSN)
			if hsn == "" {
				hsn = "MISSING"
				rep.Warnings = append(rep.Warnings, v.No+": missing HSN on "+it.Item)
			}
			hr, ok := hsnMap[hsn]
			if !ok {
				hr = &GSTR1HSNRow{HSN: hsn}
				hsnMap[hsn] = hr
			}
			hr.TaxablePaise += ip
			hsnQty[hsn] += math.Abs(amtOf(it.Qty))
		}
		if itemP == 0 {
			itemP = rupeesToPaise(math.Abs(v.Amount)) - cgstP - sgstP - igstP
			if itemP < 0 {
				itemP = 0
			}
		}
		if cgstP > 0 && sgstP > 0 && igstP > 0 {
			rep.Warnings = append(rep.Warnings, v.No+": mixed CGST/SGST and IGST on same voucher")
		}
		if cgstP != sgstP && (cgstP > 0 || sgstP > 0) && absInt64(cgstP-sgstP) > 2 {
			rep.Warnings = append(rep.Warnings, v.No+": CGST/SGST split differs by more than 2 paise")
		}
		totalP := rupeesToPaise(math.Abs(v.Amount))
		if totalP == 0 {
			totalP = itemP + cgstP + sgstP + igstP
		}
		// Allocate voucher taxes proportionally to HSN only if single HSN (avoids wrong multi-rate guess)
		if len(v.Items) == 1 {
			hsn := strings.TrimSpace(v.Items[0].HSN)
			if hsn == "" {
				hsn = "MISSING"
			}
			if hr, ok := hsnMap[hsn]; ok {
				hr.CGSTPaise += cgstP
				hr.SGSTPaise += sgstP
				hr.IGSTPaise += igstP
			}
		}
		interState := igstP > 0 || (sellerStateCode != "" && len(gstin) >= 2 && gstin[:2] != sellerStateCode)
		section := "B2CS"
		switch {
		case isCN && gstin != "":
			section = "CDNR"
		case isCN:
			section = "CDNUR"
		case cgstP == 0 && sgstP == 0 && igstP == 0:
			section = "EXEMPT"
		case gstin != "":
			section = "B2B"
		case interState && totalP > 10000000: // Rs 1,00,000 B2CL threshold (verify current rule)
			section = "B2CL"
		default:
			section = "B2CS"
		}
		row := GSTR1Row{
			InvoiceNo: v.No, DateISO: v.DateISO, Party: v.Party, PartyGSTIN: gstin, Section: section,
			TaxablePaise: itemP, CGSTPaise: cgstP, SGSTPaise: sgstP, IGSTPaise: igstP, TotalPaise: totalP,
			Taxable: fmtPaiseINR(itemP), CGST: fmtPaiseINR(cgstP), SGST: fmtPaiseINR(sgstP), IGST: fmtPaiseINR(igstP), Total: fmtPaiseINR(totalP),
		}
		switch section {
		case "B2B":
			rep.B2B = append(rep.B2B, row)
		case "B2CL":
			rep.B2CL = append(rep.B2CL, row)
		case "CDNR":
			rep.CDNR = append(rep.CDNR, row)
		case "CDNUR":
			rep.CDNUR = append(rep.CDNUR, row)
		case "EXEMPT":
			rep.Exempt = append(rep.Exempt, row)
		default:
			rep.B2CS = append(rep.B2CS, row)
		}
		sign := int64(1)
		if isCN {
			sign = -1
		}
		totTaxable += sign * itemP
		totTax += sign * (cgstP + sgstP + igstP)
		totInv += sign * totalP
	}
	hsns := make([]string, 0, len(hsnMap))
	for k := range hsnMap {
		hsns = append(hsns, k)
	}
	sort.Strings(hsns)
	for _, k := range hsns {
		hr := hsnMap[k]
		hr.Qty = strconv.FormatFloat(hsnQty[k], 'f', 2, 64)
		hr.Taxable = fmtPaiseINR(hr.TaxablePaise)
		rep.HSNSummary = append(rep.HSNSummary, *hr)
	}
	rep.TotalTaxable = fmtPaiseINR(totTaxable)
	rep.TotalTax = fmtPaiseINR(totTax)
	rep.TotalInvoice = fmtPaiseINR(totInv)
	return rep
}

func absInt64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func gstr1Handler(w http.ResponseWriter, r *http.Request) {
	fromISO := strings.TrimSpace(r.URL.Query().Get("from"))
	toISO := strings.TrimSpace(r.URL.Query().Get("to"))
	sellerState := strings.TrimSpace(r.URL.Query().Get("state"))
	rep := computeGSTR1(loadVouchers(), fromISO, toISO, sellerState)
	writeJSON(w, map[string]interface{}{"ok": true, "gstr1": rep})
}
