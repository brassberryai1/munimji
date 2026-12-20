package main

// reply.go - Tally ka jawab padhna. Pehle wahi bytes disk par, phir encoding
// theek karna, phir strict parse, aur phir ek dheela fallback - taaki asli
// data chhoot na jaye.

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// detectEncoding: BOM dekho, aur agar UTF-16 lage to UTF-8 bana do.
func detectEncoding(b []byte) (string, []byte) {
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return "utf-8 with BOM", b[3:]
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		return "utf-16le", utf16ToUTF8(b[2:], binary.LittleEndian)
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		return "utf-16be", utf16ToUTF8(b[2:], binary.BigEndian)
	}
	nul := 0
	n := len(b)
	if n > 4000 {
		n = 4000
	}
	for i := 0; i < n; i++ {
		if b[i] == 0 {
			nul++
		}
	}
	if n > 0 && nul*5 > n {
		return "utf-16le (no BOM)", utf16ToUTF8(b, binary.LittleEndian)
	}
	return "utf-8", b
}

func utf16ToUTF8(b []byte, order binary.ByteOrder) []byte {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		u = append(u, order.Uint16(b[i:]))
	}
	return []byte(string(utf16.Decode(u)))
}

// sanitizeXML: Tally ke jawab ko strict parser ke laayak banao. Tally kabhi
// bina escape wale &, C0 control characters (jaise U+0004) ya galat UTF-8
// bytes bhej deta hai; sab yahin theek hote hain. Gin bhi rakhte hain ki
// kitna saaf karna pada.
type cleanStats struct {
	Controls int
	Amps     int
	BadBytes int
	Refs     int
}

func (c cleanStats) Any() bool {
	return c.Controls+c.Amps+c.BadBytes+c.Refs > 0
}

func (c cleanStats) String() string {
	var p []string
	if c.Controls > 0 {
		p = append(p, fmt.Sprintf("%d control characters removed", c.Controls))
	}
	if c.Refs > 0 {
		p = append(p, fmt.Sprintf("%d bad character codes replaced", c.Refs))
	}
	if c.Amps > 0 {
		p = append(p, fmt.Sprintf("%d bare & escaped", c.Amps))
	}
	if c.BadBytes > 0 {
		p = append(p, "invalid UTF-8 bytes replaced")
	}
	return strings.Join(p, ", ")
}

var reCharRef = regexp.MustCompile(`&#[0-9]+;`)

func sanitizeXML(s string) (string, cleanStats) {
	var st cleanStats
	// Har reply yahan se guzarta hai. Jisme hamara test voucher hai, uski ek
	// copy rakh lo - usi par "Tally ne kya bheja" wala card chalta hai.
	if PROBE_VOUCHER_NO != "" && strings.Contains(s, PROBE_VOUCHER_NO) {
		_ = os.WriteFile(filepath.Join(rawDir(), "last-reply-probe-voucher.xml"), []byte(s), 0644)
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, " ")
		st.BadBytes = 1
	}
	// &#4; jaisa numeric reference bhi illegal character banta hai.
	if strings.Contains(s, "&#") {
		s = reCharRef.ReplaceAllStringFunc(s, func(m string) string {
			n, err := strconv.Atoi(m[2 : len(m)-1])
			if err != nil {
				return m
			}
			if (n < 0x20 && n != 9 && n != 10 && n != 13) || n == 0x7f {
				st.Refs++
				return " "
			}
			return m
		})
	}
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '&' {
			rest := s[i:]
			ok := strings.HasPrefix(rest, "&amp;") || strings.HasPrefix(rest, "&lt;") ||
				strings.HasPrefix(rest, "&gt;") || strings.HasPrefix(rest, "&quot;") ||
				strings.HasPrefix(rest, "&apos;") || strings.HasPrefix(rest, "&#")
			if !ok {
				b.WriteString("&amp;")
				st.Amps++
				continue
			}
		}
		if (c < 0x20 && c != '\n' && c != '\r' && c != '\t') || c == 0x7f {
			st.Controls++
			continue
		}
		b.WriteByte(c)
	}
	return b.String(), st
}

// dumpReply: jo bytes Tally ne bheje, wahi data file ke paas rakh do.
func dumpReply(form string, b []byte) string {
	dir := filepath.Join(BASE_DIR, PRIVATE_DIR)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return ""
	}
	p := filepath.Join(dir, "last-reply-"+form+".xml")
	if err := os.WriteFile(p, b, 0644); err != nil {
		return ""
	}
	// Jis reply me hamara test voucher hai, uski ek copy alag rakho - usi par
	// "Tally ne kya bheja" wala card chalta hai. Sirf file likhna hai.
	if PROBE_VOUCHER_NO != "" && strings.Contains(string(b), PROBE_VOUCHER_NO) {
		os.WriteFile(filepath.Join(dir, "last-reply-probe-voucher.xml"), b, 0644)
	}
	return filepath.Base(p)
}

var reVoucherBlock = regexp.MustCompile(`(?is)<VOUCHER\b[^>]*>(.*?)</VOUCHER>`)
var reTag = regexp.MustCompile(`(?is)<%s\b[^>]*>([^<]*)</%s>`)
var reAmount = regexp.MustCompile(`(?is)<AMOUNT\b[^>]*>([^<]*)</AMOUNT>`)
var reLedgerName = regexp.MustCompile(`(?is)<LEDGERNAME\b[^>]*>([^<]*)</LEDGERNAME>`)

func tagVal(block, tag string) string {
	re := regexp.MustCompile(fmt.Sprintf(`(?is)<%s\b[^>]*>([^<]*)</%s>`, tag, tag))
	m := re.FindStringSubmatch(block)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(unescapeXML(m[1]))
}

func unescapeXML(s string) string {
	r := strings.NewReplacer("&amp;", "&", "&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'")
	return r.Replace(s)
}

// looseResult: dheela reader kya dekha aur kya banaya - dono ginte hain,
// taaki chhoota hua data chup na rahe.
type looseResult struct {
	Records []map[string]string
	Blocks  int // reply me kitne <VOUCHER ...> blocks hain
	Matched int // kitne poore (band ho chuke) block mile
}

// reDSPAccInfo / reDSPAccName: report display shape ke ek row ke tukde.
var reDSPAccInfo = regexp.MustCompile(`(?is)<DSPACCINFO\b`)
var reDSPAccName = regexp.MustCompile(`(?is)<DSPACCNAME>\s*<DSPDISPNAME>(.*?)</DSPDISPNAME>`)

// reDSPDispName: har DSPDISPNAME - pehla account/particulars, doosra column.
var reDSPDispName = regexp.MustCompile(`(?is)<DSPDISPNAME>(.*?)</DSPDISPNAME>`)

// reTallyDate: reply me dikhne wali Tally date, jaise 1-Apr-2026 ya 01-Apr-2026.
var reTallyDate = regexp.MustCompile(`\b\d{1,2}-(?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec)-\d{4}\b`)
var reVoucherOpen = regexp.MustCompile(`(?is)<VOUCHER\b`)

// Voucher ke andar ki lines. Ye pehle chhod di jaati thin, isliye voucher
// kholne par sirf total dikhta tha. Ab har line bhi padhi jaati hai.
var reLedgerEntry = regexp.MustCompile(`(?is)<(?:ALL)?LEDGERENTRIES\.LIST\b[^>]*>(.*?)</(?:ALL)?LEDGERENTRIES\.LIST>`)
var reInvEntry = regexp.MustCompile(`(?is)<(?:ALL)?INVENTORYENTRIES\.LIST\b[^>]*>(.*?)</(?:ALL)?INVENTORYENTRIES\.LIST>`)
var reAcctAlloc = regexp.MustCompile(`(?is)<ACCOUNTINGALLOCATIONS\.LIST\b[^>]*>(.*?)</ACCOUNTINGALLOCATIONS\.LIST>`)
var reInvAlloc = regexp.MustCompile(`(?is)<INVENTORYALLOCATIONS\.LIST\b[^>]*>(.*?)</INVENTORYALLOCATIONS\.LIST>`)
var reBillAlloc = regexp.MustCompile(`(?is)<BILLALLOCATIONS\.LIST\b[^>]*>(.*?)</BILLALLOCATIONS\.LIST>`)
var reVoucherOpenTag = regexp.MustCompile(`(?is)<VOUCHER\b([^>]*)>`)
var reXMLAttr = regexp.MustCompile(`(?is)([A-Za-z0-9_:-]+)\s*=\s*"([^"]*)"`)

// kuch Tally builds "ALL" prefix ke bina bhejte hain - dono chalti hain
var reInvEntryOpen = regexp.MustCompile(`(?is)<(?:ALL)?INVENTORYENTRIES\.LIST\b[^>]*>`)
var reLedgerEntryOpen = regexp.MustCompile(`(?is)<(?:ALL)?LEDGERENTRIES\.LIST\b[^>]*>`)

// isTruthyXML: Tally XML boolean flags (Yes/No, True/False, 1/0).
func isTruthyXML(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "1":
		return true
	}
	return false
}

// isExcludedVoucher: cancelled, optional, or deleted vouchers must not inflate totals.
func isExcludedVoucher(r map[string]string) bool {
	return isTruthyXML(r["iscancelled"]) || isTruthyXML(r["isoptional"]) || isTruthyXML(r["isdeleted"])
}

// stripSublists: remove nested ledger/inventory/bill blocks to inspect top-level tags.
func stripSublists(block string) string {
	s := reLedgerEntry.ReplaceAllString(block, "")
	s = reInvEntry.ReplaceAllString(s, "")
	s = reInvAlloc.ReplaceAllString(s, "")
	s = reBillAlloc.ReplaceAllString(s, "")
	return s
}

func extractAttrs(openAttrStr string) map[string]string {
	out := map[string]string{}
	for _, m := range reXMLAttr.FindAllStringSubmatch(openAttrStr, -1) {
		k := strings.ToLower(strings.TrimSpace(m[1]))
		v := strings.TrimSpace(unescapeXML(m[2]))
		if k != "" && v != "" {
			out[k] = v
		}
	}
	return out
}

// parseVoucherAmountFromLines derives the authoritative voucher total and source label.
// Order: top-level <AMOUNT> outside sublists ("voucher") -> PARTYLEDGERNAME line ("party_ledger")
// -> max(Dr, Cr) ("lines") -> legacy max(abs(<AMOUNT>)) ("guess").
func parseVoucherAmountFromLines(topBlock, party, ledgersRaw, allBlock string) (float64, string) {
	if topAmt := amtOf(unescapeXML(strings.TrimSpace(tagVal(topBlock, "AMOUNT")))); topAmt != 0 {
		if topAmt < 0 {
			topAmt = -topAmt
		}
		return math.Round(topAmt*100) / 100, "voucher"
	}
	var drSum, crSum, partyAmt float64
	partyNorm := strings.ToLower(strings.TrimSpace(party))
	hasLines := false
	for _, ln := range strings.Split(ledgersRaw, "\n") {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		f := strings.Split(ln, "\t")
		if len(f) < 3 {
			continue
		}
		hasLines = true
		amt := math.Abs(amtOf(f[1]))
		if f[2] == "D" {
			drSum += amt
		} else {
			crSum += amt
		}
		if partyNorm != "" && strings.ToLower(strings.TrimSpace(f[0])) == partyNorm && amt > partyAmt {
			partyAmt = amt
		}
	}
	if partyAmt > 0 {
		return math.Round(partyAmt*100) / 100, "party_ledger"
	}
	if hasLines && (drSum > 0 || crSum > 0) {
		best := drSum
		if crSum > best {
			best = crSum
		}
		return math.Round(best*100) / 100, "lines"
	}
	var best float64
	for _, a := range reAmount.FindAllStringSubmatch(allBlock, -1) {
		v := math.Abs(amtOf(unescapeXML(strings.TrimSpace(a[1]))))
		if v > best {
			best = v
		}
	}
	if best != 0 {
		return math.Round(best*100) / 100, "guess"
	}
	return 0, ""
}

// TallyImportResponse mirrors the official TallyPrime import XML response (sample-xml.pdf).
type TallyImportResponse struct {
	Created   int      `json:"created"`
	Altered   int      `json:"altered"`
	Deleted   int      `json:"deleted"`
	LastVchID string   `json:"last_vch_id,omitempty"`
	LastMID   string   `json:"last_mid,omitempty"`
	Combined  int      `json:"combined"`
	Ignored   int      `json:"ignored"`
	Errors    int      `json:"errors"`
	Cancelled int      `json:"cancelled"`
	VchNumber string   `json:"vch_number,omitempty"`
	LineError []string `json:"line_errors,omitempty"`
}

func parseTallyImportResponse(respXML string) TallyImportResponse {
	var r TallyImportResponse
	r.Created = int(amtOf(tagVal(respXML, "CREATED")))
	r.Altered = int(amtOf(tagVal(respXML, "ALTERED")))
	r.Deleted = int(amtOf(tagVal(respXML, "DELETED")))
	r.LastVchID = strings.TrimSpace(tagVal(respXML, "LASTVCHID"))
	r.LastMID = strings.TrimSpace(tagVal(respXML, "LASTMID"))
	r.Combined = int(amtOf(tagVal(respXML, "COMBINED")))
	r.Ignored = int(amtOf(tagVal(respXML, "IGNORED")))
	r.Errors = int(amtOf(tagVal(respXML, "ERRORS")))
	r.Cancelled = int(amtOf(tagVal(respXML, "CANCELLED")))
	r.VchNumber = strings.TrimSpace(tagVal(respXML, "VCHNUMBER"))
	reLE := regexp.MustCompile(`(?is)<LINEERROR\b[^>]*>(.*?)</LINEERROR>`)
	for _, m := range reLE.FindAllStringSubmatch(respXML, -1) {
		if msg := strings.TrimSpace(unescapeXML(m[1])); msg != "" {
			r.LineError = append(r.LineError, msg)
		}
	}
	return r
}

// UDF: Tally ke user-defined field, jaise <UDF:BROKERNAME> ya <UDF:BAGWEIGHT>
var reUDFTag = regexp.MustCompile(`(?is)<UDF:([A-Za-z0-9_. ]+)\b[^>]*>([^<]*)</UDF:[A-Za-z0-9_. ]+>`)
var reLedgerOpen = regexp.MustCompile(`(?is)<LEDGER\b`)

// looseVouchers: strict parse fail ho jaye to bhi voucher records nikaalo.
func looseVouchers(s string) looseResult {
	var res looseResult
	res.Blocks = len(reVoucherOpen.FindAllString(s, -1))
	for _, m := range reVoucherBlock.FindAllStringSubmatch(s, -1) {
		res.Matched++
		fullTag := m[0]
		block := m[1]
		row := map[string]string{}
		if om := reVoucherOpenTag.FindStringSubmatch(fullTag); len(om) == 2 {
			for ak, av := range extractAttrs(om[1]) {
				switch ak {
				case "vchtype":
					row["vouchertypename"] = av
				case "remoteid", "guid", "masterid", "alterid":
					row[ak] = av
				}
			}
		}
		topBlock := stripSublists(block)
		for _, t := range []string{
			"DATE", "VOUCHERTYPENAME", "VOUCHERNUMBER", "PARTYLEDGERNAME", "NARRATION",
			"GUID", "MASTERID", "ALTERID", "REMOTEID",
			"PERSISTEDVIEW", "ISINVOICE", "ISCANCELLED", "ISOPTIONAL", "ISDELETED",
		} {
			if v := tagVal(topBlock, t); v != "" {
				row[strings.ToLower(t)] = v
			} else if t == "DATE" || t == "VOUCHERTYPENAME" || t == "VOUCHERNUMBER" || t == "PARTYLEDGERNAME" || t == "NARRATION" {
				if row[strings.ToLower(t)] == "" {
					if v2 := tagVal(block, t); v2 != "" {
						row[strings.ToLower(t)] = v2
					}
				}
			}
		}
		// Extract ledger lines BEFORE deciding voucher total so party ledger & allocations are used.
		led := ledgerLinesOf(block)
		if led != "" {
			row["_ledgers"] = led
		}
		party := row["partyledgername"]
		if party == "" {
			if l := reLedgerName.FindStringSubmatch(block); len(l) == 2 {
				party = strings.TrimSpace(unescapeXML(l[1]))
				row["partyledgername"] = party
			}
		}
		if amt, src := parseVoucherAmountFromLines(topBlock, party, led, block); amt != 0 {
			row["amount"] = fmt.Sprintf("%.2f", amt)
			row["_amount_src"] = src
		}
		if it := itemLinesOf(block); it != "" {
			row["_items"] = it
		}
		if ud := udfLinesOf(block); ud != "" {
			row["_udf"] = ud
		}
		if fl := voucherFieldsOf(block); fl != "" {
			row["_fields"] = fl
		}
		censusBlock(row["vouchertypename"], block)
		if len(row) > 0 {
			res.Records = append(res.Records, row)
		}
	}
	return res
}

var reTagOpen = regexp.MustCompile(`<([A-Za-z0-9_.:]+)`)

// tagCensus: reply me kaun-kaun se tags hain aur kitne - isse pata chalta hai
// Tally ne report bheji hai ya kuch aur.
func tagCensus(s string, n int) string {
	counts := map[string]int{}
	for _, m := range reTagOpen.FindAllStringSubmatch(s, -1) {
		counts[strings.ToUpper(m[1])]++
	}
	type kv struct {
		k string
		v int
	}
	list := make([]kv, 0, len(counts))
	for k, v := range counts {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	if len(list) > n {
		list = list[:n]
	}
	parts := make([]string, 0, len(list))
	for _, it := range list {
		parts = append(parts, fmt.Sprintf("%s %d", it.k, it.v))
	}
	return strings.Join(parts, ", ")
}

var reEnvelopePrefix = regexp.MustCompile(`(?is)^\s*<ENVELOPE>.*?<BODY>`)

// stripEnvelope: jawab ke shuru ka envelope hata do, taaki asli content dikhe.
func stripEnvelope(s string) string {
	return reEnvelopePrefix.ReplaceAllString(s, "<BODY>")
}

// monthsBetween: FROM_DATE se TO_DATE tak har mahine ka (pehla din, aakhri din).
func monthsBetween(from, to string) [][2]string {
	if len(from) != 8 || len(to) != 8 {
		return nil
	}
	y, mth := 0, 0
	fmt.Sscanf(from[0:4], "%d", &y)
	fmt.Sscanf(from[4:6], "%d", &mth)
	if y == 0 || mth == 0 {
		return nil
	}
	var out [][2]string
	for i := 0; i < 240; i++ {
		if mth < 1 || mth > 12 {
			break
		}
		start := fmt.Sprintf("%04d%02d01", y, mth)
		last := time.Date(y, time.Month(mth)+1, 0, 0, 0, 0, 0, time.UTC).Day()
		end := fmt.Sprintf("%04d%02d%02d", y, mth, last)
		if end < from || start > to {
			mth++
			if mth > 12 {
				mth = 1
				y++
			}
			continue
		}
		if start < from {
			start = from
		}
		if end > to {
			end = to
		}
		out = append(out, [2]string{start, end})
		if end >= to {
			break
		}
		mth++
		if mth > 12 {
			mth = 1
			y++
		}
	}
	return out
}

// dateSpanMonths: reply me jo dates hain wo kitne mahine chhoote hain.
func dateSpanMonths(rows []map[string]string) int {
	lo, hi := "", ""
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if len(d) != 8 {
			continue
		}
		if lo == "" || d < lo {
			lo = d
		}
		if d > hi {
			hi = d
		}
	}
	if lo == "" {
		return 0
	}
	return len(monthsBetween(lo, hi))
}

// distinctDates: kitne alag-alag voucher dates hain.
func distinctDates(rows []map[string]string) int {
	seen := map[string]bool{}
	for _, r := range rows {
		if d := strings.TrimSpace(pick(r, "date", "vchdate")); d != "" {
			seen[d] = true
		}
	}
	return len(seen)
}

// dedupVouchers: walk me ek voucher do baar na aaye.
func dedupVouchers(rows []map[string]string) []map[string]string {
	idx := map[string]int{}
	out := make([]map[string]string, 0, len(rows))
	for _, r := range rows {
		guid := strings.ToLower(strings.TrimSpace(pick(r, "guid")))
		vt := strings.ToLower(strings.TrimSpace(pick(r, "vouchertypename", "vchtype", "type")))
		vno := strings.ToLower(strings.TrimSpace(pick(r, "vouchernumber", "vno", "no")))
		dt := strings.TrimSpace(pick(r, "date", "vchdate"))
		pty := strings.ToLower(strings.TrimSpace(pick(r, "partyledgername", "partyledger", "party")))
		// 2.0: Never dedup blank keys. Prefer Tally GUID; fallback includes voucher type
		// (so SH/28 != DN/28) and omits amount (so altered bills replace stale copies).
		if guid == "" && vno == "" && pick(r, "amount") == "" {
			out = append(out, r)
			continue
		}
		k := ""
		if guid != "" {
			k = "guid:" + guid
		} else if vno != "" {
			k = strings.Join([]string{"vch", vt, dt, vno, pty}, "|")
		} else {
			k = strings.Join([]string{"amt", vt, dt, pty, pick(r, "amount")}, "|")
		}
		if i, ok := idx[k]; ok {
			// Ek hi voucher do baar: jis copy me zyada lines hain wahi rakho.
			// Pehle cache wali copy jeet jaati thi, isliye incremental sync ke
			// baad voucher bina lines ka reh jaata tha.
			if rowLineCount(r) > rowLineCount(out[i]) {
				out[i] = r
			} else {
				// Sirf line data copy karo - number, date, party, amount kabhi
				// nahi. Warna ek voucher doosre ki pehchaan le leta hai.
				for _, kk := range []string{"_ledgers", "_items", "_shape"} {
					if vv, ok := r[kk]; ok && vv != "" {
						if _, has := out[i][kk]; !has {
							out[i][kk] = vv
						}
					}
				}
				// _fields/_udf naam->value hain, isliye key ke hisaab se jodo:
				// purane record me jo field nahi thi wo naye se aa jaye, par
				// kisi doosre voucher ki cheez nahi ghusni chahiye.
				out[i]["_fields"] = unionLines(out[i]["_fields"], r["_fields"])
				out[i]["_udf"] = unionLines(out[i]["_udf"], r["_udf"])
			}
			continue
		}
		idx[k] = len(out)
		out = append(out, r)
	}
	return out
}

// unionLines: "naam\tvalue" lines ka union, pehla (purana) jeetta hai.
func unionLines(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	seen := map[string]bool{}
	var out []string
	for _, l := range strings.Split(a, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		seen[strings.SplitN(l, "\t", 2)[0]] = true
		out = append(out, l)
	}
	for _, l := range strings.Split(b, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		k := strings.SplitN(l, "\t", 2)[0]
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// rowLineCount: is row me kitni line entries hain (ledger + item).
func rowLineCount(r map[string]string) int {
	n := 0
	for _, k := range []string{"_ledgers", "_items"} {
		if v := strings.TrimSpace(r[k]); v != "" {
			n += len(strings.Split(v, "\n"))
		}
	}
	return n
}

var reDSPInfo = regexp.MustCompile(`(?is)<DSPACCINFO\b`)

// dspRows: Tally ki report display shape (DSPACCINFO/DSPDISPNAME/DSPCLAMT).
// Isme voucher nahi hote, sirf naam aur amount - Trial Balance ke liye kaam ka.
func dspRows(s string) []map[string]string {
	parts := reDSPInfo.Split(s, -1)
	var out []map[string]string
	for i, p := range parts {
		if i == 0 {
			continue
		}
		name := tagVal(p, "DSPDISPNAME")
		if name == "" {
			continue
		}
		row := map[string]string{"name": name, "_shape": "dsp"}
		if v := tagVal(p, "DSPCLAMT"); v != "" {
			row["closingbalance"] = v
		} else if v := tagVal(p, "DSPDRAMT"); v != "" {
			row["closingbalance"] = v
		}
		// 1.58: Stock Summary report quantity bhi bhejti hai to use bhi lo.
		for _, t := range []string{"DSPCLQTY", "DSPCLOSINGQTY", "DSPCLOSINGBALANCE"} {
			if v := tagVal(p, t); v != "" {
				row["closingqty"] = v
				break
			}
		}
		for _, t := range []string{"DSPOPQTY", "DSPOPENINGQTY", "DSPOPENINGBALANCE"} {
			if v := tagVal(p, t); v != "" {
				row["openingqty"] = v
				break
			}
		}
		out = append(out, row)
	}
	return out
}

var reCompanyName = regexp.MustCompile(`(?is)<COMPANY\s+NAME="([^"]+)"`)

// companyNames: Tally ne jo companies report ki hain, sab ke naam.
func companyNames(resp string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range reCompanyName.FindAllStringSubmatch(resp, -1) {
		n := strings.TrimSpace(unescapeXML(m[1]))
		if n == "" || seen[strings.ToLower(n)] {
			continue
		}
		seen[strings.ToLower(n)] = true
		out = append(out, n)
	}
	return out
}

// dateSpan: records me sabse pehli aur sabse aakhri voucher date.
func dateSpan(rows []map[string]string) string {
	lo, hi := "", ""
	for _, r := range rows {
		d := strings.TrimSpace(pick(r, "date", "vchdate"))
		if d == "" {
			continue
		}
		if lo == "" || d < lo {
			lo = d
		}
		if d > hi {
			hi = d
		}
	}
	if lo == "" {
		return ""
	}
	return fmt.Sprintf("voucher dates: %s to %s (%d records)", lo, hi, len(rows))
}

// replyHead: pehle 300 characters, ek line me, log ke liye.
func replyHead(s string) string {
	return firstChars(strings.Join(strings.Fields(s), " "), 300)
}

func parseLedgerSeg(seg string) (name string, amt float64, dr string, ok bool) {
	own := reBillAlloc.ReplaceAllString(seg, "")
	own = reInvAlloc.ReplaceAllString(own, "")
	own = reAcctAlloc.ReplaceAllString(own, "")
	name = strings.TrimSpace(unescapeXML(tagVal(own, "LEDGERNAME")))
	if name == "" {
		return "", 0, "", false
	}
	amt = amtOf(unescapeXML(strings.TrimSpace(tagVal(own, "AMOUNT"))))
	dr = "C"
	if amt < 0 {
		dr = "D"
	}
	switch strings.ToLower(strings.TrimSpace(tagVal(own, "ISDEEMEDPOSITIVE"))) {
	case "yes", "true", "1":
		dr = "D"
	case "no", "false", "0":
		dr = "C"
	}
	if amt < 0 {
		amt = -amt
	}
	return name, amt, dr, true
}

// ledgerLinesOf: reads top-level ledger entries AND nested <ACCOUNTINGALLOCATIONS.LIST>
// inside inventory entries (item-invoice mode per TallyPrime Sample XML) without double-counting.
func ledgerLinesOf(block string) string {
	var out []string
	topSeen := map[string]bool{}
	for _, m := range reLedgerEntry.FindAllStringSubmatch(block, -1) {
		name, amt, dr, ok := parseLedgerSeg(m[1])
		if !ok {
			continue
		}
		topSeen[strings.ToLower(name)] = true
		out = append(out, fmt.Sprintf("%s\t%.2f\t%s", name, amt, dr))
	}
	type allocSum struct {
		name string
		amt  float64
		dr   string
	}
	allocOrder := []string{}
	allocMap := map[string]*allocSum{}
	for _, im := range reInvEntry.FindAllStringSubmatch(block, -1) {
		for _, am := range reAcctAlloc.FindAllStringSubmatch(im[1], -1) {
			name, amt, dr, ok := parseLedgerSeg(am[1])
			if !ok {
				continue
			}
			key := strings.ToLower(name)
			if topSeen[key] {
				continue
			}
			ck := key + "|" + dr
			if prev, exists := allocMap[ck]; exists {
				prev.amt += amt
			} else {
				allocMap[ck] = &allocSum{name: name, amt: amt, dr: dr}
				allocOrder = append(allocOrder, ck)
			}
		}
	}
	for _, ck := range allocOrder {
		a := allocMap[ck]
		out = append(out, fmt.Sprintf("%s\t%.2f\t%s", a.name, a.amt, a.dr))
	}
	return strings.Join(out, "\n")
}

// itemLinesOf: voucher ki inventory entries -> "item\tqty\trate\tamount\tgodown".
func itemLinesOf(block string) string {
	var out []string
	invBlocks := reInvEntry.FindAllStringSubmatch(block, -1)
	if len(invBlocks) == 0 {
		invBlocks = reInvAlloc.FindAllStringSubmatch(block, -1)
	}
	for _, m := range invBlocks {
		seg := m[1]
		item := strings.TrimSpace(unescapeXML(tagVal(seg, "STOCKITEMNAME")))
		if item == "" {
			continue
		}
		qty := strings.TrimSpace(unescapeXML(tagVal(seg, "BILLEDQTY")))
		if qty == "" {
			qty = strings.TrimSpace(unescapeXML(tagVal(seg, "ACTUALQTY")))
		}
		ownSeg := reAcctAlloc.ReplaceAllString(seg, "")
		rate := math.Abs(amtOf(unescapeXML(strings.TrimSpace(tagVal(ownSeg, "RATE")))))
		amt := math.Abs(amtOf(unescapeXML(strings.TrimSpace(tagVal(ownSeg, "AMOUNT")))))
		godown := strings.TrimSpace(unescapeXML(tagVal(seg, "GODOWNNAME")))
		// line par lage UDF (jaise gross/less/nett ya bori ka vajan)
		ud := []string{}
		for _, u := range reUDFTag.FindAllStringSubmatch(seg, -1) {
			nm := strings.TrimSpace(u[1])
			vv := strings.TrimSpace(unescapeXML(u[2]))
			if nm != "" && vv != "" {
				ud = append(ud, nm+"="+vv)
			}
		}
		// Invoice par jo dikhta hai wahi: HSN, GST%, aur item ki description
		// (usme hi bori ka vajan likha hota hai - jaisa likha hai waisa).
		ex := []string{}
		// Har field ke liye Tally ke kai possible tag naam. Jo mila wahi; na
		// mila to field khaali rehta hai (0 nahi).
		wants := [][2]interface{}{
			{"HSN", []string{"HSNCODE", "HSN", "GSTHSNNAME", "HSNNAME"}},
			{"GST", []string{"GSTTAXRATE", "GSTRATE", "GST RATE", "TAXRATE", "GSTRATEDETAILS"}},
			{"RATE2", []string{"RATE", "ACTUALRATE", "BILLEDRATE"}},
			{"DESC", []string{"DESCRIPTION", "BASICUSERDESCRIPTION", "NARRATION"}},
		}
		for _, w := range wants {
			key := w[0].(string)
			for _, tg := range w[1].([]string) {
				if vv := strings.TrimSpace(unescapeXML(tagVal(seg, tg))); vv != "" {
					if key == "RATE2" {
						if rate == 0 {
							if rv := amtOf(vv); rv != 0 {
								rate = rv
							}
						}
						continue
					}
					ex = append(ex, key+"="+vv)
					break
				}
			}
		}
		out = append(out, fmt.Sprintf("%s\t%s\t%.2f\t%.2f\t%s\t%s\t%s", item, qty, rate, amt, godown, strings.Join(ud, ";"), strings.Join(ex, ";")))
	}
	return strings.Join(out, "\n")
}

// udfLinesOf: user-defined fields jo Tally ne bheje -> "NAAM\tvalue".
func udfLinesOf(block string) string {
	var out []string
	seen := map[string]bool{}
	for _, m := range reUDFTag.FindAllStringSubmatch(block, -1) {
		name := strings.TrimSpace(m[1])
		val := strings.TrimSpace(unescapeXML(m[2]))
		if name == "" || val == "" {
			continue
		}
		seen[strings.ToUpper(name)] = true
		out = append(out, name+"\t"+val)
	}
	// 1.57: broker/salesman Tally me UDF nahi, apna field hota hai - wo
	// <SALESMANNAME> jaisa tag bankar aata hai, UDF: ke bina. Use bhi lo.
	// 1.64: Rajiv ke apne TDL ke field naam - SVCHSalesmanName salesman hai,
	// $$DLFREIGHT freight ki rakam. Naam wahin se, andaza nahi.
	for _, f := range [][2]string{
		{"SALESMANNAME", "SALESMANNAME"},
		{"SVCHSALESMANNAME", "SALESMANNAME"},
		{"SVCHSalesmanName", "SALESMANNAME"},
		{"BROKER", "BROKER"},
		{"BROKERNAME", "BROKERNAME"},
		{"BASICBROKERNAME", "BROKERNAME"},
		{"DLFREIGHT", "DLFREIGHT"},
		{"SVCHPARTYLEDGERNAME", "PARTYLEDGERNAME"},
		// All 21 Spice House UDFs preserved verbatim (legacy typos kept exact)
		{"TDLFREIGHT", "TDLFREIGHT"},
		{"ShGrandTotal", "ShGrandTotal"},
		{"ShWeightLess", "ShWeightLess"},
		{"ShWeightLessT", "ShWeightLessT"},
		{"itemmarka", "itemmarka"},
		{"Vmeter", "Vmeter"},
		{"VmeterTotal", "VmeterTotal"},
		{"IsMultiMeterDetail", "IsMultiMeterDetail"},
		{"Lessperkgmaster", "Lessperkgmaster"},
		{"despatchthroughName", "despatchthroughName"},
		{"despatchtDestName", "despatchtDestName"},
		{"BasicShippedBy", "BasicShippedBy"},
		{"BasicShippedBy1", "BasicShippedBy1"},
		{"BasicShippedDEST", "BasicShippedDEST"},
		{"BasicFinalDestination", "BasicFinalDestination"},
		{"EnableDespatchthrough", "EnableDespatchthrough"},
		{"EnableDespatchtDest", "EnableDespatchtDest"},
		{"Citynamestorage", "Citynamestorage"},
		{"EIBuyercityname", "EIBuyercityname"},
		{"TMFldBal", "TMFldBal"},
		{"OTSCustomizedFormat", "OTSCustomizedFormat"},
	} {
		if seen[strings.ToUpper(f[1])] {
			continue
		}
		if v := strings.TrimSpace(unescapeXML(tagVal(block, f[0]))); v != "" {
			seen[strings.ToUpper(f[1])] = true
			out = append(out, f[1]+"\t"+v)
		}
	}
	return strings.Join(out, "\n")
}

// voucherFieldsOf: bill par chhapte wahi field - reference, transport,
// destination, e-way bill, L.R no, party GSTIN. Jo Tally ne bheja wahi.
func voucherFieldsOf(block string) string {
	want := [][2]string{
		{"REFERENCE", "Reference"},
		// 1.57: invoice par "Challan No." - DN select karne par Tally yahi
		// bharta hai. Ye tags sirf padhe jaate hain, maange nahi jaate.
		{"CHALLANNUMBER", "Challan no"},
		{"CHALLANNO", "Challan no"},
		{"CHALLAN", "Challan no"},
		{"VOUCHERREFERENCENO", "Reference no"},
		{"DISPATCHTHROUGH", "Transport"},
		// 1.63: dispatch block ke apne tag - transport, LR, gaadi ka number
		{"TRANSPORTERNAME", "Transport"},
		// 1.64: TDL ke apne naam jo Rajiv ne bheje
		{"DLFREIGHT", "Freight"},
		{"SVCHPARTYLEDGERNAME", "Party ledger"},
		{"TRANSPORTERID", "Transporter ID"},
		{"LRNO", "L.R no"},
		{"RRNONO", "L.R no"},
		{"VEHICLENUMBER", "Vehicle no"},
		{"DESTINATION", "Destination"},
		{"BILLTOPLACE", "Destination"},
		{"BASICBUYERNAME", "Buyer"},
		{"PARTYGSTIN", "Party GSTIN"},
		{"CONSIGNEEGSTIN", "Consignee GSTIN"},
		{"BILLOFSUPPLYSTATE", "State"},
		{"EWAYBILLNO", "E-way bill"},
		{"DUE_DATE", "Due date"},
	}
	// 1.61: Delivery Note number Tally me Dispatch Details ke tracking numbers
	// me hota hai - na Challan No., na Reference, na UDF.
	var tn []string
	for _, tag := range []string{"TRACKINGNUMBER", "DELIVERYNOTENO", "DELIVERYNOTE"} {
		for _, m := range regexp.MustCompile(`(?is)<`+tag+`(?:\s[^>]*)?>([^<]*)</`+tag+`>`).FindAllStringSubmatch(block, -1) {
			v := strings.TrimSpace(unescapeXML(m[1]))
			if v != "" && !strings.EqualFold(v, "Not Applicable") {
				tn = append(tn, v)
			}
		}
	}
	seen := map[string]bool{}
	var out []string
	if len(tn) > 0 {
		out = append(out, "Delivery note no(s)\t"+strings.Join(tn, ", "))
		seen["Delivery note no(s)"] = true
	}
	for _, w := range want {
		v := strings.TrimSpace(unescapeXML(tagVal(block, w[0])))
		if v == "" || seen[w[1]] {
			continue
		}
		seen[w[1]] = true
		out = append(out, w[1]+"\t"+v)
	}
	return strings.Join(out, "\n")
}
