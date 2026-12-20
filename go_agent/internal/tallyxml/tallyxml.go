// Package tallyxml implements multi-step TallyPrime XML extraction, UDF preservation, and response validation.
package tallyxml

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/brassberrynine/munimji/go_agent/internal/paise"
)

type LedgerEntry struct {
	LedgerName       string            `json:"ledger_name"`
	AmountPaise      int64             `json:"amount_paise"`
	IsDeemedPositive bool              `json:"is_deemed_positive"`
	Source           string            `json:"source"`
	CustomUDFs       map[string]string `json:"custom_udfs,omitempty"`
}

type InventoryEntry struct {
	StockItemName string            `json:"stock_item_name"`
	BilledQty     string            `json:"billed_qty"`
	Rate          string            `json:"rate"`
	HSNCode       string            `json:"hsn_code"`
	AmountPaise   int64             `json:"amount_paise"`
	CustomUDFs    map[string]string `json:"custom_udfs,omitempty"`
}

type Voucher struct {
	GUID             string            `json:"guid"`
	RemoteID         string            `json:"remote_id"`
	AlterID          int64             `json:"alter_id"`
	Date             string            `json:"date"`
	FY               string            `json:"fy"`
	VoucherType      string            `json:"voucher_type"`
	VoucherNumber    string            `json:"voucher_number"`
	PartyLedgerName  string            `json:"party_ledger_name"`
	PartyGSTIN       string            `json:"party_gstin"`
	Narration        string            `json:"narration"`
	TotalPaise       int64             `json:"total_paise"`
	DrTotalPaise     int64             `json:"dr_total_paise"`
	CrTotalPaise     int64             `json:"cr_total_paise"`
	IsBalanced       bool              `json:"is_balanced"`
	TotalSource      string            `json:"total_source"`
	LedgerEntries    []LedgerEntry     `json:"ledger_entries"`
	InventoryEntries []InventoryEntry  `json:"inventory_entries"`
	CustomUDFs       map[string]string `json:"custom_udfs,omitempty"`
}

type ImportResult struct {
	OK         bool     `json:"ok"`
	Created    int      `json:"created"`
	Altered    int      `json:"altered"`
	Deleted    int      `json:"deleted"`
	Ignored    int      `json:"ignored"`
	Errors     int      `json:"errors"`
	Exceptions int      `json:"exceptions"`
	LineErrors []string `json:"line_errors"`
}

type rawEnvelope struct {
	Vouchers []rawVoucher `xml:"BODY>DATA>COLLECTION>VOUCHER"`
}

type rawAlloc struct {
	LedgerName       string `xml:"LEDGERNAME"`
	Amount           string `xml:"AMOUNT"`
	IsDeemedPositive string `xml:"ISDEEMEDPOSITIVE"`
}

type rawInv struct {
	StockItemName    string     `xml:"STOCKITEMNAME"`
	BilledQty        string     `xml:"BILLEDQTY"`
	Rate             string     `xml:"RATE"`
	GSTHSNName       string     `xml:"GSTHSNNAME"`
	Amount           string     `xml:"AMOUNT"`
	IsDeemedPositive string     `xml:"ISDEEMEDPOSITIVE"`
	AcctAllocs       []rawAlloc `xml:"ACCOUNTINGALLOCATIONS.LIST"`
}

type rawVoucher struct {
	GUID            string     `xml:"GUID"`
	RemoteID        string     `xml:"REMOTEID"`
	AlterID         int64      `xml:"ALTERID"`
	Date            string     `xml:"DATE"`
	VoucherTypeName string     `xml:"VOUCHERTYPENAME"`
	VoucherNumber   string     `xml:"VOUCHERNUMBER"`
	PartyLedgerName string     `xml:"PARTYLEDGERNAME"`
	PartyGSTIN      string     `xml:"PARTYGSTIN"`
	Narration       string     `xml:"NARRATION"`
	Amount          string     `xml:"AMOUNT"`
	AllLedgers      []rawAlloc `xml:"ALLLEDGERENTRIES.LIST"`
	Ledgers         []rawAlloc `xml:"LEDGERENTRIES.LIST"`
	AllInventory    []rawInv   `xml:"ALLINVENTORYENTRIES.LIST"`
}

func signedPaise(rawAmt, isDP string) int64 {
	v, err := paise.ParsePaise(rawAmt)
	if err != nil {
		return 0
	}
	dp := strings.ToLower(strings.TrimSpace(isDP))
	if dp == "yes" || dp == "true" || dp == "1" {
		if v > 0 {
			return -v
		}
		return v
	}
	if dp == "no" || dp == "false" || dp == "0" {
		if v < 0 {
			return -v
		}
		return v
	}
	return v
}

// ParseVouchersXML parses Tally XML using the multi-step allocation hierarchy.
func ParseVouchersXML(data []byte) ([]Voucher, error) {
	var env rawEnvelope
	if err := xml.Unmarshal(data, &env); err != nil {
		return nil, fmt.Errorf("xml decode error: %w", err)
	}
	out := make([]Voucher, 0, len(env.Vouchers))
	for _, rv := range env.Vouchers {
		v := Voucher{
			GUID:            strings.TrimSpace(rv.GUID),
			RemoteID:        strings.TrimSpace(rv.RemoteID),
			AlterID:         rv.AlterID,
			Date:            strings.TrimSpace(rv.Date),
			FY:              paise.FinancialYearForDate(rv.Date),
			VoucherType:     strings.TrimSpace(rv.VoucherTypeName),
			VoucherNumber:   strings.TrimSpace(rv.VoucherNumber),
			PartyLedgerName: strings.TrimSpace(rv.PartyLedgerName),
			PartyGSTIN:      strings.TrimSpace(rv.PartyGSTIN),
			Narration:       strings.TrimSpace(rv.Narration),
			CustomUDFs:      map[string]string{},
		}
		if v.RemoteID == "" {
			v.RemoteID = v.GUID
		}
		seen := map[string]bool{}
		addLedger := func(a rawAlloc, src string) {
			name := strings.TrimSpace(a.LedgerName)
			amt := signedPaise(a.Amount, a.IsDeemedPositive)
			if name == "" && amt == 0 {
				return
			}
			key := name + "|" + strconv.FormatInt(amt, 10)
			if src == "ACCOUNTINGALLOCATIONS.LIST" && seen[key] {
				return
			}
			seen[key] = true
			v.LedgerEntries = append(v.LedgerEntries, LedgerEntry{
				LedgerName:       name,
				AmountPaise:      amt,
				IsDeemedPositive: amt < 0,
				Source:           src,
			})
		}
		for _, a := range rv.AllLedgers {
			addLedger(a, "ALLLEDGERENTRIES.LIST")
		}
		for _, a := range rv.Ledgers {
			addLedger(a, "LEDGERENTRIES.LIST")
		}
		var invSum int64
		for _, ri := range rv.AllInventory {
			amt := signedPaise(ri.Amount, ri.IsDeemedPositive)
			if amt < 0 {
				invSum += -amt
			} else {
				invSum += amt
			}
			v.InventoryEntries = append(v.InventoryEntries, InventoryEntry{
				StockItemName: strings.TrimSpace(ri.StockItemName),
				BilledQty:     strings.TrimSpace(ri.BilledQty),
				Rate:          strings.TrimSpace(ri.Rate),
				HSNCode:       strings.TrimSpace(ri.GSTHSNName),
				AmountPaise:   amt,
			})
			for _, aa := range ri.AcctAllocs {
				addLedger(aa, "ACCOUNTINGALLOCATIONS.LIST")
			}
		}
		for _, le := range v.LedgerEntries {
			if le.AmountPaise < 0 {
				v.DrTotalPaise += -le.AmountPaise
			} else {
				v.CrTotalPaise += le.AmountPaise
			}
		}
		topAmt, _ := paise.ParsePaise(rv.Amount)
		if topAmt < 0 {
			topAmt = -topAmt
		}
		switch {
		case v.DrTotalPaise > 0 && v.CrTotalPaise > 0:
			v.TotalPaise = v.DrTotalPaise
			if v.CrTotalPaise > v.TotalPaise {
				v.TotalPaise = v.CrTotalPaise
			}
			v.TotalSource = "ledger_dr_cr"
		case v.DrTotalPaise > 0 || v.CrTotalPaise > 0:
			v.TotalPaise = v.DrTotalPaise + v.CrTotalPaise
			v.TotalSource = "ledger_single_side"
		case invSum > 0:
			v.TotalPaise = invSum
			v.TotalSource = "inventory_sum"
		case topAmt > 0:
			v.TotalPaise = topAmt
			v.TotalSource = "voucher_amount_fallback"
		default:
			v.TotalSource = "empty"
		}
		v.IsBalanced = v.DrTotalPaise == v.CrTotalPaise
		out = append(out, v)
	}
	return out, nil
}

// ParseImportResponse inspects <CREATED>, <ALTERED>, <ERRORS>, <EXCEPTIONS>, and <LINEERROR>.
// HTTP 200 alone never indicates success in TallyPrime.
func ParseImportResponse(data []byte) ImportResult {
	var parsed struct {
		Created    int      `xml:"CREATED"`
		Altered    int      `xml:"ALTERED"`
		Deleted    int      `xml:"DELETED"`
		Ignored    int      `xml:"IGNORED"`
		Errors     int      `xml:"ERRORS"`
		Exceptions int      `xml:"EXCEPTIONS"`
		LineErrors []string `xml:"LINEERROR"`
	}
	if err := xml.Unmarshal(data, &parsed); err != nil {
		return ImportResult{OK: false, Errors: 1, LineErrors: []string{"invalid xml response: " + err.Error()}}
	}
	ok := parsed.Errors == 0 && parsed.Exceptions == 0 && len(parsed.LineErrors) == 0 && (parsed.Created+parsed.Altered+parsed.Deleted) > 0
	return ImportResult{
		OK:         ok,
		Created:    parsed.Created,
		Altered:    parsed.Altered,
		Deleted:    parsed.Deleted,
		Ignored:    parsed.Ignored,
		Errors:     parsed.Errors,
		Exceptions: parsed.Exceptions,
		LineErrors: parsed.LineErrors,
	}
}

// DeterministicRemoteID produces a stable idempotency ID for Tally imports.
func DeterministicRemoteID(company, vchType, vchNo, dateYMD, clientTxID string) string {
	seed := clientTxID
	if seed == "" {
		seed = company + "|" + vchType + "|" + vchNo + "|" + dateYMD
	}
	sum := sha256.Sum256([]byte("munimji://tally/" + seed))
	return hex.EncodeToString(sum[:16])
}

func xmlEsc(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
	return r.Replace(s)
}

// BuildImportVoucherXML emits idempotent IMPORTDATA XML including all exact custom UDF tags.
func BuildImportVoucherXML(companyName string, v Voucher) (string, error) {
	if v.DrTotalPaise != v.CrTotalPaise && len(v.LedgerEntries) > 0 {
		diff := v.DrTotalPaise - v.CrTotalPaise
		if diff > 1 || diff < -1 {
			return "", fmt.Errorf("unbalanced voucher: dr=%d cr=%d", v.DrTotalPaise, v.CrTotalPaise)
		}
	}
	rid := v.RemoteID
	if rid == "" {
		rid = DeterministicRemoteID(companyName, v.VoucherType, v.VoucherNumber, v.Date, "")
	}
	var b strings.Builder
	b.WriteString(`<ENVELOPE><HEADER><TALLYREQUEST>Import Data</TALLYREQUEST></HEADER><BODY><IMPORTDATA>`)
	b.WriteString(`<REQUESTDESC><REPORTNAME>Vouchers</REPORTNAME><STATICVARIABLES><SVCURRENTCOMPANY>`)
	b.WriteString(xmlEsc(companyName))
	b.WriteString(`</SVCURRENTCOMPANY></STATICVARIABLES></REQUESTDESC><REQUESTDATA><TALLYMESSAGE xmlns:UDF="TallyUDF">`)
	fmt.Fprintf(&b, `<VOUCHER REMOTEID="%s" VCHTYPE="%s" ACTION="Create">`, xmlEsc(rid), xmlEsc(v.VoucherType))
	fmt.Fprintf(&b, `<DATE>%s</DATE><GUID>%s</GUID><VOUCHERTYPENAME>%s</VOUCHERTYPENAME>`, xmlEsc(v.Date), xmlEsc(rid), xmlEsc(v.VoucherType))
	fmt.Fprintf(&b, `<VOUCHERNUMBER>%s</VOUCHERNUMBER><PARTYLEDGERNAME>%s</PARTYLEDGERNAME>`, xmlEsc(v.VoucherNumber), xmlEsc(v.PartyLedgerName))
	fmt.Fprintf(&b, `<PARTYGSTIN>%s</PARTYGSTIN><NARRATION>%s</NARRATION>`, xmlEsc(v.PartyGSTIN), xmlEsc(v.Narration))
	for k, val := range v.CustomUDFs {
		if val == "" {
			continue
		}
		fmt.Fprintf(&b, `<UDF:%s.LIST DESC="%s" ISLIST="YES"><UDF:%s>%s</UDF:%s></UDF:%s.LIST>`, xmlEsc(k), xmlEsc(k), xmlEsc(k), xmlEsc(val), xmlEsc(k), xmlEsc(k))
	}
	for _, le := range v.LedgerEntries {
		dp := "No"
		if le.AmountPaise < 0 {
			dp = "Yes"
		}
		fmt.Fprintf(&b, `<ALLLEDGERENTRIES.LIST><LEDGERNAME>%s</LEDGERNAME><ISDEEMEDPOSITIVE>%s</ISDEEMEDPOSITIVE><AMOUNT>%s</AMOUNT></ALLLEDGERENTRIES.LIST>`,
			xmlEsc(le.LedgerName), dp, paise.FormatPlain(le.AmountPaise))
	}
	b.WriteString(`</VOUCHER></TALLYMESSAGE></REQUESTDATA></IMPORTDATA></BODY></ENVELOPE>`)
	return b.String(), nil
}
