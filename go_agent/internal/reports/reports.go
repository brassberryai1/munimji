// Package reports computes GSTR-1, Trial Balance, Trading, P&L, and Balance Sheet using int64 paise math.
package reports

import (
	"regexp"
	"strings"

	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
)

var gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)

type GSTR1Record struct {
	VoucherNumber string `json:"voucher_number"`
	Date          string `json:"date"`
	Party         string `json:"party_ledger_name"`
	GSTIN         string `json:"gstin"`
	TaxablePaise  int64  `json:"taxable_paise"`
	CGSTPaise     int64  `json:"cgst_paise"`
	SGSTPaise     int64  `json:"sgst_paise"`
	IGSTPaise     int64  `json:"igst_paise"`
	TotalPaise    int64  `json:"invoice_value_paise"`
}

func BuildGSTR1(vouchers []tallyxml.Voucher, companyState string) map[string]any {
	b2b, b2cl, b2cs, cdnr, cdnur := []GSTR1Record{}, []GSTR1Record{}, []GSTR1Record{}, []GSTR1Record{}, []GSTR1Record{}
	issues := []string{}
	var totTaxable, totCGST, totSGST, totIGST, totInv int64
	for _, v := range vouchers {
		vt := strings.ToLower(v.VoucherType)
		isSale := strings.Contains(vt, "sales")
		isCDN := strings.Contains(vt, "credit note") || strings.Contains(vt, "debit note")
		if !isSale && !isCDN {
			continue
		}
		gstin := strings.ToUpper(strings.TrimSpace(v.PartyGSTIN))
		if gstin != "" && !gstinRe.MatchString(gstin) {
			issues = append(issues, "Invalid GSTIN on "+v.VoucherNumber+": "+gstin)
		}
		var cgst, sgst, igst, taxable int64
		for _, le := range v.LedgerEntries {
			ln := strings.ToLower(le.LedgerName)
			a := le.AmountPaise
			if a < 0 {
				a = -a
			}
			switch {
			case strings.Contains(ln, "cgst"):
				cgst += a
			case strings.Contains(ln, "sgst") || strings.Contains(ln, "utgst"):
				sgst += a
			case strings.Contains(ln, "igst"):
				igst += a
			case strings.Contains(ln, "sales") || strings.Contains(ln, "export"):
				taxable += a
			}
		}
		if taxable == 0 && v.TotalPaise > (cgst+sgst+igst) {
			taxable = v.TotalPaise - (cgst + sgst + igst)
		}
		rec := GSTR1Record{
			VoucherNumber: v.VoucherNumber,
			Date:          v.Date,
			Party:         v.PartyLedgerName,
			GSTIN:         gstin,
			TaxablePaise:  taxable,
			CGSTPaise:     cgst,
			SGSTPaise:     sgst,
			IGSTPaise:     igst,
			TotalPaise:    v.TotalPaise,
		}
		if isCDN {
			if gstin != "" {
				cdnr = append(cdnr, rec)
			} else {
				cdnur = append(cdnur, rec)
			}
			continue
		}
		inter := igst > 0 || (len(gstin) >= 2 && gstin[:2] != companyState)
		if gstin != "" {
			b2b = append(b2b, rec)
		} else if inter && v.TotalPaise > 25000000 {
			b2cl = append(b2cl, rec)
		} else {
			b2cs = append(b2cs, rec)
		}
		totTaxable += taxable
		totCGST += cgst
		totSGST += sgst
		totIGST += igst
		totInv += v.TotalPaise
	}
	return map[string]any{
		"b2b":               b2b,
		"b2cl":              b2cl,
		"b2cs":              b2cs,
		"cdnr":              cdnr,
		"cdnur":             cdnur,
		"validation_issues": issues,
		"totals": map[string]int64{
			"taxable_paise":       totTaxable,
			"cgst_paise":          totCGST,
			"sgst_paise":          totSGST,
			"igst_paise":          totIGST,
			"invoice_value_paise": totInv,
		},
	}
}

func BuildTrialBalance(vouchers []tallyxml.Voucher) map[string]any {
	bals := map[string]int64{}
	for _, v := range vouchers {
		for _, le := range v.LedgerEntries {
			bals[le.LedgerName] += le.AmountPaise
		}
	}
	var dr, cr int64
	rows := []map[string]any{}
	for name, net := range bals {
		if net < 0 {
			dr += -net
		} else {
			cr += net
		}
		rows = append(rows, map[string]any{"ledger_name": name, "closing_paise": net})
	}
	diff := dr - cr
	if diff < 0 {
		diff = -diff
	}
	return map[string]any{
		"rows":               rows,
		"debit_total_paise":  dr,
		"credit_total_paise": cr,
		"diff_paise":         diff,
		"is_balanced":        diff <= 1,
	}
}

func BuildPnLAndTrading(vouchers []tallyxml.Voucher, closingStockPaise int64) map[string]any {
	bals := map[string]int64{}
	for _, v := range vouchers {
		for _, le := range v.LedgerEntries {
			bals[le.LedgerName] += le.AmountPaise
		}
	}
	var sales, purchases, directExp, indirectExp, assets, liab, equity int64
	for name, net := range bals {
		nl := strings.ToLower(name)
		switch {
		case strings.Contains(nl, "sales"):
			sales += net
		case strings.Contains(nl, "purchase"):
			purchases += -net
		case strings.Contains(nl, "freight") || strings.Contains(nl, "dalali"):
			directExp += -net
		case strings.Contains(nl, "expense") || strings.Contains(nl, "rent") || strings.Contains(nl, "salary"):
			indirectExp += -net
		case strings.Contains(nl, "capital"):
			equity += net
		case strings.Contains(nl, "cgst") || strings.Contains(nl, "sgst") || strings.Contains(nl, "igst"):
			liab += net
		default:
			assets += -net
		}
	}
	grossProfit := (sales + closingStockPaise) - (purchases + directExp)
	netProfit := grossProfit - indirectExp
	totalAssets := assets + closingStockPaise
	totalLE := liab + equity + netProfit
	diff := totalAssets - totalLE
	if diff < 0 {
		diff = -diff
	}
	return map[string]any{
		"trading_account": map[string]int64{
			"sales_paise":           sales,
			"purchases_paise":       purchases,
			"direct_expenses_paise": directExp,
			"closing_stock_paise":   closingStockPaise,
			"gross_profit_paise":    grossProfit,
		},
		"profit_and_loss": map[string]int64{
			"gross_profit_bf_paise":   grossProfit,
			"indirect_expenses_paise": indirectExp,
			"net_profit_paise":        netProfit,
		},
		"balance_sheet": map[string]any{
			"assets_paise":                   totalAssets,
			"total_liabilities_equity_paise": totalLE,
			"diff_paise":                     diff,
			"is_balanced":                    diff <= 1,
		},
	}
}
