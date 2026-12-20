//go:build !console

package main

import (
	"fmt"
	"html"
	"math"
	"net/http"
	"strings"
)

func findVoucherByNo(no string) (VoucherFull, bool) {
	for _, v := range loadVouchers() {
		if sameVoucherNo(v.No, no) {
			return v, true
		}
	}
	return VoucherFull{}, false
}

func invoiceTitleForProfile() string {
	if cfg, err := loadBusinessTypesConfig(); err == nil {
		res := resolveBusinessProfile(cfg, loadSavedBusinessProfile())
		if strings.TrimSpace(res.InvoiceTitle) != "" {
			return res.InvoiceTitle
		}
	}
	return "Tax Invoice"
}

func renderCompactInvoiceHTML(v VoucherFull, p spiceProfile, title, pageCSS, widthCSS string) string {
	var b strings.Builder
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(html.EscapeString(title + " " + v.No))
	b.WriteString("</title><style>")
	b.WriteString(pageCSS)
	b.WriteString("body{font-family:system-ui,sans-serif;margin:0 auto;padding:8px;color:#111;")
	b.WriteString(widthCSS)
	b.WriteString("}h2{margin:0 0 2px;font-size:15px}small{color:#555}table{width:100%;border-collapse:collapse;margin-top:6px;font-size:11px}th,td{border-bottom:1px solid #ddd;padding:3px 2px;text-align:left}.r{text-align:right}.udf{font-size:10px;color:#333;margin-top:6px}</style></head><body>")
	if p.Name != "" {
		b.WriteString("<h2>" + html.EscapeString(p.Name) + "</h2>")
	}
	if p.GSTIN != "" {
		b.WriteString("<small>GSTIN: " + html.EscapeString(p.GSTIN) + "</small><br>")
	}
	b.WriteString("<strong>" + html.EscapeString(title) + "</strong> &middot; " + html.EscapeString(v.No) + " &middot; " + html.EscapeString(v.Date) + "<br>")
	b.WriteString("Party: <b>" + html.EscapeString(v.Party) + "</b><br>")
	if c := v.Fields["Party GSTIN"]; c != "" {
		b.WriteString("<small>Party GSTIN: " + html.EscapeString(c) + "</small><br>")
	}
	b.WriteString("<table><tr><th>Item</th><th class=\"r\">Qty</th><th class=\"r\">Amt</th></tr>")
	for _, it := range v.Items {
		b.WriteString(fmt.Sprintf("<tr><td>%s<br><small>HSN: %s</small></td><td class=\"r\">%s</td><td class=\"r\">%s</td></tr>",
			html.EscapeString(it.Item), html.EscapeString(it.HSN), html.EscapeString(it.Qty),
			html.EscapeString(fmtPaiseINR(rupeesToPaise(math.Abs(it.Amount))))))
	}
	b.WriteString("</table><table>")
	for _, l := range v.Ledgers {
		if strings.EqualFold(l.Name, v.Party) {
			continue
		}
		up := strings.ToUpper(l.Name)
		if strings.Contains(up, "CGST") || strings.Contains(up, "SGST") || strings.Contains(up, "IGST") ||
			strings.Contains(up, "PACKING") || strings.Contains(up, "LABOUR") || strings.Contains(up, "DALALI") ||
			strings.Contains(up, "FREIGHT") || strings.Contains(up, "ROUND OFF") {
			b.WriteString(fmt.Sprintf("<tr><td>%s</td><td class=\"r\">%s</td></tr>",
				html.EscapeString(l.Name), html.EscapeString(fmtPaiseINR(rupeesToPaise(math.Abs(l.Amount))))))
		}
	}
	b.WriteString(fmt.Sprintf("<tr><th>Total</th><th class=\"r\">%s</th></tr></table>",
		html.EscapeString(fmtPaiseINR(rupeesToPaise(math.Abs(v.Amount))))))
	// Spice House UDF summary (exact verbatim field keys)
	udfKeys := []string{"OTSCustomizedFormat", "itemmarka", "ShWeightLess", "ShWeightLessT", "TDLFREIGHT",
		"despatchthroughName", "despatchtDestName", "BasicShippedBy", "BasicFinalDestination", "EIBuyercityname"}
	var uParts []string
	for _, k := range udfKeys {
		if val := strings.TrimSpace(v.Udf[k]); val != "" {
			uParts = append(uParts, html.EscapeString(k)+": "+html.EscapeString(val))
		}
	}
	if len(uParts) > 0 {
		b.WriteString("<div class=\"udf\">" + strings.Join(uParts, " &middot; ") + "</div>")
	}
	b.WriteString("<script>window.onload=function(){/* browser Print -> Save PDF or thermal printer */};</script></body></html>")
	return b.String()
}

func renderInvoiceA5HTML(v VoucherFull, p spiceProfile, title string) string {
	return renderCompactInvoiceHTML(v, p, title, "@page{size:A5 portrait;margin:8mm;}", "max-width:132mm;")
}

func renderInvoiceThermal80HTML(v VoucherFull, p spiceProfile, title string) string {
	return renderCompactInvoiceHTML(v, p, title, "@page{size:80mm auto;margin:2mm;}", "width:76mm;")
}

func serveCompactPrint(w http.ResponseWriter, r *http.Request, thermal bool) {
	no := strings.TrimSpace(r.URL.Query().Get("no"))
	v, ok := findVoucherByNo(no)
	if !ok {
		http.Error(w, "Voucher not found", http.StatusNotFound)
		return
	}
	p := loadSpiceProfile()
	title := invoiceTitleForProfile()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if thermal {
		_, _ = w.Write([]byte(renderInvoiceThermal80HTML(v, p, title)))
		return
	}
	_, _ = w.Write([]byte(renderInvoiceA5HTML(v, p, title)))
}

func printA5Handler(w http.ResponseWriter, r *http.Request)        { serveCompactPrint(w, r, false) }
func printThermal80Handler(w http.ResponseWriter, r *http.Request) { serveCompactPrint(w, r, true) }
