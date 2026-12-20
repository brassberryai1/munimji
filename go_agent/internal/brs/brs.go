// Package brs performs Bank Reconciliation Statement matching with SHA-256 deduplication and closing-balance guard.
package brs

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/brassberrynine/munimji/go_agent/internal/paise"
	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
)

type Txn struct {
	TxHash       string `json:"tx_hash"`
	Date         string `json:"tx_date"`
	Narration    string `json:"narration"`
	RefNo        string `json:"ref_no"`
	DebitPaise   int64  `json:"debit_paise"`
	CreditPaise  int64  `json:"credit_paise"`
	BalancePaise int64  `json:"balance_paise"`
}

func Reconcile(csvText, accountName string, vouchers []tallyxml.Voucher, openingOverride, closingOverride *int64) (map[string]any, error) {
	r := csv.NewReader(strings.NewReader(strings.TrimSpace(csvText)))
	rows, err := r.ReadAll()
	if err != nil || len(rows) < 2 {
		return nil, fmt.Errorf("invalid bank statement CSV")
	}
	header := rows[0]
	col := func(keys ...string) int {
		for i, h := range header {
			hl := strings.ToLower(strings.TrimSpace(h))
			for _, k := range keys {
				if strings.Contains(hl, k) {
					return i
				}
			}
		}
		return -1
	}
	iDate, iNarr, iRef := col("date"), col("narr", "desc", "particular"), col("ref", "chq", "utr")
	iDr, iCr, iBal := col("debit", "withdraw", "dr"), col("credit", "deposit", "cr"), col("balance", "closing")

	seen := map[string]bool{}
	var txns []Txn
	var totDr, totCr, firstBal, lastBal int64
	haveBal := false
	dups := 0

	for _, row := range rows[1:] {
		get := func(idx int) string {
			if idx >= 0 && idx < len(row) {
				return strings.TrimSpace(row[idx])
			}
			return ""
		}
		dt, narr, ref := get(iDate), get(iNarr), get(iRef)
		dr, _ := paise.ParsePaise(get(iDr))
		if dr < 0 {
			dr = -dr
		}
		cr, _ := paise.ParsePaise(get(iCr))
		if cr < 0 {
			cr = -cr
		}
		bal, _ := paise.ParsePaise(get(iBal))
		if !haveBal && iBal >= 0 {
			firstBal = bal - cr + dr
			haveBal = true
		}
		if iBal >= 0 {
			lastBal = bal
		}
		norm := strings.ToLower(strings.Join(strings.Fields(narr), " "))
		sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d|%s|%s", dt, dr, cr, strings.ToLower(ref), norm)))
		h := hex.EncodeToString(sum[:])
		if seen[h] {
			dups++
			continue
		}
		seen[h] = true
		totDr += dr
		totCr += cr
		txns = append(txns, Txn{TxHash: h, Date: dt, Narration: narr, RefNo: ref, DebitPaise: dr, CreditPaise: cr, BalancePaise: bal})
	}

	openP := firstBal
	if openingOverride != nil {
		openP = *openingOverride
	}
	closeP := lastBal
	if closingOverride != nil {
		closeP = *closingOverride
	}
	expected := openP + totCr - totDr
	mismatch := expected - closeP
	absMis := mismatch
	if absMis < 0 {
		absMis = -absMis
	}

	type bv struct {
		GUID    string
		VchNo   string
		Amt     int64
		Matched bool
	}
	var bankEntries []bv
	for _, v := range vouchers {
		for _, le := range v.LedgerEntries {
			if strings.EqualFold(strings.TrimSpace(le.LedgerName), strings.TrimSpace(accountName)) {
				bankEntries = append(bankEntries, bv{GUID: v.GUID, VchNo: v.VoucherNumber, Amt: le.AmountPaise})
			}
		}
	}
	matchedCount := 0
	unmatched := []Txn{}
	for _, t := range txns {
		net := t.CreditPaise - t.DebitPaise
		hit := false
		for i := range bankEntries {
			if !bankEntries[i].Matched && -bankEntries[i].Amt == net {
				bankEntries[i].Matched = true
				matchedCount++
				hit = true
				break
			}
		}
		if !hit {
			unmatched = append(unmatched, t)
		}
	}

	return map[string]any{
		"account_name":           accountName,
		"transaction_count":      len(txns),
		"duplicates_skipped":     dups,
		"opening_paise":          openP,
		"total_credits_paise":    totCr,
		"total_debits_paise":     totDr,
		"expected_closing_paise": expected,
		"reported_closing_paise": closeP,
		"mismatch_paise":         mismatch,
		"is_balanced":            absMis <= 1,
		"matched_count":          matchedCount,
		"unmatched_bank":         unmatched,
	}, nil
}
