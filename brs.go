//go:build !console

package main

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
)

type BankTxn struct {
	Date      string `json:"date"`
	Narration string `json:"narration"`
	Ref       string `json:"ref,omitempty"`
	DebitP    int64  `json:"debit_paise"`
	CreditP   int64  `json:"credit_paise"`
	BalanceP  int64  `json:"balance_paise"`
	Hash      string `json:"hash"`
	Matched   bool   `json:"matched"`
	VoucherNo string `json:"voucher_no,omitempty"`
}

type BRSReport struct {
	OpeningPaise  int64     `json:"opening_paise"`
	TotalCreditsP int64     `json:"total_credits_paise"`
	TotalDebitsP  int64     `json:"total_debits_paise"`
	ExpectedClose int64     `json:"expected_closing_paise"`
	ActualClose   int64     `json:"actual_closing_paise"`
	Balanced      bool      `json:"balanced"`
	MismatchPaise int64     `json:"mismatch_paise"`
	MismatchAlert string    `json:"mismatch_alert,omitempty"`
	DedupDropped  int       `json:"dedup_dropped"`
	MatchedCount  int       `json:"matched_count"`
	UnmatchedCnt  int       `json:"unmatched_count"`
	Transactions  []BankTxn `json:"transactions"`
}

func txnHash(t BankTxn) string {
	normNarr := strings.Join(strings.Fields(strings.ToLower(t.Narration)), " ")
	amt := t.CreditP - t.DebitP
	raw := fmt.Sprintf("%s|%d|%s|%s", strings.TrimSpace(t.Date), amt, strings.ToLower(strings.TrimSpace(t.Ref)), normNarr)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:12])
}

func parseBankCSV(r io.Reader) ([]BankTxn, int, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, 0, err
	}
	if len(rows) < 2 {
		return nil, 0, fmt.Errorf("bank CSV needs a header row and at least one transaction row")
	}
	hdr := rows[0]
	colDate, colNarr, colRef, colDr, colCr, colBal := -1, -1, -1, -1, -1, -1
	for i, h := range hdr {
		l := strings.ToLower(strings.TrimSpace(h))
		switch {
		case colDate < 0 && strings.Contains(l, "date"):
			colDate = i
		case colNarr < 0 && (strings.Contains(l, "narr") || strings.Contains(l, "desc") || strings.Contains(l, "particular")):
			colNarr = i
		case colRef < 0 && (strings.Contains(l, "ref") || strings.Contains(l, "chq") || strings.Contains(l, "utr")):
			colRef = i
		case colDr < 0 && (strings.Contains(l, "debit") || strings.Contains(l, "withdraw")):
			colDr = i
		case colCr < 0 && (strings.Contains(l, "credit") || strings.Contains(l, "deposit")):
			colCr = i
		case colBal < 0 && strings.Contains(l, "bal"):
			colBal = i
		}
	}
	if colDate < 0 || (colDr < 0 && colCr < 0) {
		return nil, 0, fmt.Errorf("could not detect required columns (Date, Debit/Credit)")
	}
	cell := func(row []string, idx int) string {
		if idx < 0 || idx >= len(row) {
			return ""
		}
		return strings.TrimSpace(row[idx])
	}
	seen := map[string]bool{}
	dups := 0
	var out []BankTxn
	for _, row := range rows[1:] {
		dt := cell(row, colDate)
		if dt == "" {
			continue
		}
		tx := BankTxn{
			Date:      dt,
			Narration: cell(row, colNarr),
			Ref:       cell(row, colRef),
			DebitP:    rupeesToPaise(math.Abs(amtOf(cell(row, colDr)))),
			CreditP:   rupeesToPaise(math.Abs(amtOf(cell(row, colCr)))),
			BalanceP:  rupeesToPaise(amtOf(cell(row, colBal))),
		}
		tx.Hash = txnHash(tx)
		if seen[tx.Hash] {
			dups++
			continue
		}
		seen[tx.Hash] = true
		out = append(out, tx)
	}
	return out, dups, nil
}

// reconcileBankCheck enforces Opening + Credits - Debits == Closing (within 1 paisa tolerance).
func reconcileBankCheck(openingPaise, actualClosingPaise int64, txns []BankTxn, vs []VoucherFull) BRSReport {
	rep := BRSReport{
		OpeningPaise: openingPaise,
		ActualClose:  actualClosingPaise,
		Transactions: make([]BankTxn, len(txns)),
	}
	copy(rep.Transactions, txns)

	// Build voucher lookup bucket by exact paise amount
	byAmt := map[int64][]string{}
	for _, v := range vs {
		if v.IsCancelled || v.IsOptional || v.IsDeleted {
			continue
		}
		vt := strings.ToLower(v.Type)
		if !strings.Contains(vt, "receipt") && !strings.Contains(vt, "payment") && !strings.Contains(vt, "contra") {
			continue
		}
		ap := rupeesToPaise(math.Abs(v.Amount))
		byAmt[ap] = append(byAmt[ap], v.No)
	}
	used := map[string]bool{}
	for i := range rep.Transactions {
		t := &rep.Transactions[i]
		rep.TotalCreditsP += t.CreditP
		rep.TotalDebitsP += t.DebitP
		amt := t.CreditP
		if amt == 0 {
			amt = t.DebitP
		}
		for _, vno := range byAmt[amt] {
			if !used[vno] {
				t.Matched = true
				t.VoucherNo = vno
				used[vno] = true
				break
			}
		}
		if t.Matched {
			rep.MatchedCount++
		} else {
			rep.UnmatchedCnt++
		}
	}
	rep.ExpectedClose = openingPaise + rep.TotalCreditsP - rep.TotalDebitsP
	ok, diff := balanceCheckPaise(rep.ExpectedClose, actualClosingPaise, 1)
	rep.Balanced = ok
	rep.MismatchPaise = diff
	if !ok {
		rep.MismatchAlert = fmt.Sprintf("Closing balance mismatch: expected %s, statement shows %s (diff %s). Do not auto-approve.",
			fmtPaiseINR(rep.ExpectedClose), fmtPaiseINR(actualClosingPaise), fmtPaiseINR(diff))
	}
	sort.Slice(rep.Transactions, func(i, j int) bool { return rep.Transactions[i].Date < rep.Transactions[j].Date })
	return rep
}

func brsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		CSV            string  `json:"csv"`
		OpeningRupees  float64 `json:"opening_rupees"`
		ClosingRupees  float64 `json:"closing_rupees"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.CSV) == "" {
		http.Error(w, "Provide csv, opening_rupees, closing_rupees", http.StatusBadRequest)
		return
	}
	txns, dups, err := parseBankCSV(strings.NewReader(body.CSV))
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	rep := reconcileBankCheck(rupeesToPaise(body.OpeningRupees), rupeesToPaise(body.ClosingRupees), txns, loadVouchers())
	rep.DedupDropped = dups
	writeJSON(w, map[string]interface{}{"ok": true, "brs": rep})
}
