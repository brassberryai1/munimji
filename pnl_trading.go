//go:build !console

package main

import (
	"math"
	"net/http"
	"sort"
	"strings"
)

type PnLLine struct {
	Ledger string `json:"ledger"`
	Paise  int64  `json:"paise"`
	Amount string `json:"amount"`
}

type TradingPnLReport struct {
	Period           string    `json:"period"`
	SalesLines       []PnLLine `json:"sales_lines"`
	PurchaseLines    []PnLLine `json:"purchase_lines"`
	DirectExpLines   []PnLLine `json:"direct_expense_lines"`
	IndirectExpLines []PnLLine `json:"indirect_expense_lines"`
	IndirectIncLines []PnLLine `json:"indirect_income_lines"`
	TotalSales       string    `json:"total_sales"`
	TotalPurchases   string    `json:"total_purchases"`
	TotalDirectExp   string    `json:"total_direct_expense"`
	GrossProfit      string    `json:"gross_profit"`
	GrossProfitPaise int64     `json:"gross_profit_paise"`
	TotalIndirectExp string    `json:"total_indirect_expense"`
	TotalIndirectInc string    `json:"total_indirect_income"`
	NetProfit        string    `json:"net_profit"`
	NetProfitPaise   int64     `json:"net_profit_paise"`
	Note             string    `json:"note"`
}

func mapToPnLLines(m map[string]int64) ([]PnLLine, int64) {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]PnLLine, 0, len(keys))
	var sum int64
	for _, k := range keys {
		p := m[k]
		sum += p
		out = append(out, PnLLine{Ledger: k, Paise: p, Amount: fmtPaiseINR(p)})
	}
	return out, sum
}

func computeTradingPnL(vs []VoucherFull, fromISO, toISO string) TradingPnLReport {
	salesM := map[string]int64{}
	purchM := map[string]int64{}
	dirExpM := map[string]int64{}
	indExpM := map[string]int64{}
	indIncM := map[string]int64{}

	for _, v := range vs {
		if v.IsCancelled || v.IsOptional || v.IsDeleted {
			continue
		}
		if fromISO != "" && v.DateISO < fromISO {
			continue
		}
		if toISO != "" && v.DateISO > toISO {
			continue
		}
		vt := strings.ToLower(strings.TrimSpace(v.Type))
		for _, l := range v.Ledgers {
			nm := strings.TrimSpace(l.Name)
			up := strings.ToUpper(nm)
			if nm == "" || isTaxLedger(nm) || strings.Contains(up, "ROUND OFF") {
				continue
			}
			if strings.EqualFold(nm, v.Party) {
				continue
			}
			p := rupeesToPaise(math.Abs(l.Amount))
			switch {
			case strings.Contains(vt, "sale") || strings.Contains(vt, "invoice"):
				if strings.Contains(up, "PACKING") || strings.Contains(up, "LABOUR") || strings.Contains(up, "FREIGHT") {
					indIncM[nm] += p
				} else if !l.Dr {
					salesM[nm] += p
				}
			case strings.Contains(vt, "credit note"):
				if l.Dr {
					salesM[nm] -= p
				}
			case strings.Contains(vt, "purchase"):
				if strings.Contains(up, "FREIGHT") || strings.Contains(up, "LOADING") || strings.Contains(up, "COOLIE") {
					dirExpM[nm] += p
				} else if l.Dr {
					purchM[nm] += p
				}
			case strings.Contains(vt, "debit note"):
				if !l.Dr {
					purchM[nm] -= p
				}
			case strings.Contains(vt, "payment") || strings.Contains(vt, "journal"):
				if strings.Contains(up, "DALALI") || strings.Contains(up, "BROKER") || strings.Contains(up, "SALARY") ||
					strings.Contains(up, "RENT") || strings.Contains(up, "ELECTRIC") || strings.Contains(up, "INTEREST") ||
					strings.Contains(up, "EXP") {
					if l.Dr {
						indExpM[nm] += p
					}
				}
			}
		}
	}
	sLines, sTot := mapToPnLLines(salesM)
	pLines, pTot := mapToPnLLines(purchM)
	dLines, dTot := mapToPnLLines(dirExpM)
	ieLines, ieTot := mapToPnLLines(indExpM)
	iiLines, iiTot := mapToPnLLines(indIncM)
	gp := sTot - pTot - dTot
	np := gp + iiTot - ieTot
	return TradingPnLReport{
		Period:           strings.TrimSpace(fromISO) + " to " + strings.TrimSpace(toISO),
		SalesLines:       sLines,
		PurchaseLines:    pLines,
		DirectExpLines:   dLines,
		IndirectExpLines: ieLines,
		IndirectIncLines: iiLines,
		TotalSales:       fmtPaiseINR(sTot),
		TotalPurchases:   fmtPaiseINR(pTot),
		TotalDirectExp:   fmtPaiseINR(dTot),
		GrossProfit:      fmtPaiseINR(gp),
		GrossProfitPaise: gp,
		TotalIndirectExp: fmtPaiseINR(ieTot),
		TotalIndirectInc: fmtPaiseINR(iiTot),
		NetProfit:        fmtPaiseINR(np),
		NetProfitPaise:   np,
		Note:             "Computed from synced voucher ledger lines excluding opening/closing stock valuation. Verify final figures against TallyPrime Trading/P&L.",
	}
}

func pnlTradingHandler(w http.ResponseWriter, r *http.Request) {
	fromISO := strings.TrimSpace(r.URL.Query().Get("from"))
	toISO := strings.TrimSpace(r.URL.Query().Get("to"))
	rep := computeTradingPnL(loadVouchers(), fromISO, toISO)
	writeJSON(w, map[string]interface{}{"ok": true, "pnl": rep})
}
