package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/brassberrynine/munimji/go_agent/internal/paise"
	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
)

func TestPaiseExactMath(t *testing.T) {
	p, err := paise.ParsePaise("1,23,456.78")
	if err != nil || p != 12345678 {
		t.Fatalf("expected 12345678, got %d (err=%v)", p, err)
	}
	c, s, i := paise.SplitGST(100001, 5, false)
	if i != 0 || c+s != 5000 {
		t.Fatalf("unexpected intra GST split: c=%d s=%d i=%d", c, s, i)
	}
}

func TestTallyLineErrorTrap(t *testing.T) {
	xmlFail := []byte(`<RESPONSE><CREATED>0</CREATED><ERRORS>1</ERRORS><LINEERROR>Ledger not found</LINEERROR></RESPONSE>`)
	res := tallyxml.ParseImportResponse(xmlFail)
	if res.OK || len(res.LineErrors) != 1 {
		t.Fatalf("expected failure on LINEERROR, got %+v", res)
	}
}

func TestEndpointsEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	srv, err := NewServer(tmp, "../../../config", tmp, "http://127.0.0.1:9999")
	if err != nil {
		t.Fatalf("NewServer failed: %v", err)
	}
	srv.SenderFunc = func(xmlPayload string) ([]byte, error) {
		return []byte(`<RESPONSE><CREATED>1</CREATED><ERRORS>0</ERRORS></RESPONSE>`), nil
	}
	h := srv.Routes()

	// Check 31 presets
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/v2/business-profiles", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("profiles GET status=%d", rec.Code)
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if int(out["preset_count"].(float64)) != 31 {
		t.Fatalf("expected 31 presets, got %v", out["preset_count"])
	}

	// Check 21 UDFs
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, httptest.NewRequest("GET", "/api/v2/tdl/registry", nil))
	var udfOut map[string]any
	_ = json.Unmarshal(rec2.Body.Bytes(), &udfOut)
	if int(udfOut["count"].(float64)) != 21 {
		t.Fatalf("expected 21 UDFs, got %v", udfOut["count"])
	}

	// Staging gate blocks direct push without approval
	subBody := `{"client_tx_id":"tx-1","company_name":"Spice House","ready_for_pc":true,"voucher":{"date":"20261220","voucher_type":"Sales","voucher_number":"SH/001","ledger_entries":[{"ledger_name":"Buyer","amount_paise":-105000},{"ledger_name":"Sales","amount_paise":100000},{"ledger_name":"CGST","amount_paise":2500},{"ledger_name":"SGST","amount_paise":2500}]}}`
	rec3 := httptest.NewRecorder()
	h.ServeHTTP(rec3, httptest.NewRequest("POST", "/api/v2/staging/submit", bytes.NewBufferString(subBody)))
	if rec3.Code != http.StatusCreated {
		t.Fatalf("submit failed: %d %s", rec3.Code, rec3.Body.String())
	}
	rec4 := httptest.NewRecorder()
	h.ServeHTTP(rec4, httptest.NewRequest("POST", "/api/v2/staging/confirm", bytes.NewBufferString(`{"client_tx_id":"tx-1","owner_approved":false,"backup_confirmed":true}`)))
	if rec4.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without approval, got %d", rec4.Code)
	}
}
