//go:build !console

package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

type UDFEntry struct {
	Name            string `json:"name"`
	DataType        string `json:"data_type"`
	Index           int    `json:"index"`
	ObjectLevel     string `json:"object_level"`
	ParentAggregate string `json:"parent_aggregate,omitempty"`
	SourceFile      string `json:"source_file"`
	SourceLine      int    `json:"source_line"`
	XMLTag          string `json:"xml_tag"`
}

type UDFRegistryFile struct {
	SchemaVersion string     `json:"schema_version"`
	SourceFolder  string     `json:"source_folder"`
	Conflicts     []string   `json:"conflicts,omitempty"`
	UDFs          []UDFEntry `json:"udfs"`
}

var (
	reSystemUDFHeader = regexp.MustCompile(`(?i)^\s*\[\s*System\s*:\s*UDF\s*\]`)
	reAnySectionHdr   = regexp.MustCompile(`^\s*\[[^\]]+\]`)
	reUDFDecl         = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*([A-Za-z]+)\s*:\s*(\d+)`)
	reBlockComment    = regexp.MustCompile(`(?s)/\*.*?\*/`)
)

func decodeTDLBytes(b []byte) string {
	switch {
	case len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF:
		return string(b[3:])
	case len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE:
		raw := b[2:]
		if len(raw)%2 == 1 {
			raw = raw[:len(raw)-1]
		}
		u := make([]uint16, len(raw)/2)
		for i := range u {
			u[i] = binary.LittleEndian.Uint16(raw[i*2:])
		}
		return string(utf16.Decode(u))
	case len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF:
		raw := b[2:]
		if len(raw)%2 == 1 {
			raw = raw[:len(raw)-1]
		}
		u := make([]uint16, len(raw)/2)
		for i := range u {
			u[i] = binary.BigEndian.Uint16(raw[i*2:])
		}
		return string(utf16.Decode(u))
	default:
		// Windows-1252 safe fallback: replace invalid non-UTF8 bytes cleanly.
		if bytes.ContainsRune(b, 0) {
			u := make([]uint16, len(b)/2)
			for i := range u {
				u[i] = binary.LittleEndian.Uint16(b[i*2:])
			}
			return string(utf16.Decode(u))
		}
		return string(b)
	}
}

func inferUDFLevel(name string) string {
	low := strings.ToLower(name)
	switch {
	case strings.Contains(low, "citynamestorage") || strings.Contains(low, "lessperkgmaster"):
		return "Ledger_or_StockItem"
	case strings.Contains(low, "marka") || strings.Contains(low, "vmeter") && !strings.Contains(low, "total"):
		return "InventoryEntry"
	case strings.Contains(low, "tmfldbal"):
		return "Voucher_or_Ledger"
	case strings.Contains(low, "otscustomizedformat"):
		return "Voucher_or_Company"
	default:
		return "Voucher"
	}
}

// scanTDLFolder parses all .tdl and .txt files in folder, preserving exact UDF casing and detecting conflicts.
func scanTDLFolder(folder string) (UDFRegistryFile, error) {
	reg := UDFRegistryFile{SchemaVersion: "2.0.0", SourceFolder: folder, UDFs: []UDFEntry{}}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return reg, err
	}
	seen := map[string]UDFEntry{}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(ent.Name()))
		if ext != ".tdl" && ext != ".txt" {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(folder, ent.Name()))
		if err != nil {
			continue
		}
		txt := reBlockComment.ReplaceAllStringFunc(decodeTDLBytes(raw), func(m string) string {
			return strings.Repeat("\n", strings.Count(m, "\n"))
		})
		inUDF := false
		for i, line := range strings.Split(strings.ReplaceAll(txt, "\r\n", "\n"), "\n") {
			if ci := strings.Index(line, ";"); ci >= 0 {
				line = line[:ci]
			}
			trim := strings.TrimSpace(line)
			if trim == "" {
				continue
			}
			if reSystemUDFHeader.MatchString(trim) {
				inUDF = true
				continue
			}
			if reAnySectionHdr.MatchString(trim) {
				inUDF = false
				continue
			}
			if !inUDF {
				continue
			}
			m := reUDFDecl.FindStringSubmatch(trim)
			if len(m) != 4 {
				continue
			}
			idxNum, _ := strconv.Atoi(m[3])
			entry := UDFEntry{
				Name:        m[1],
				DataType:    m[2],
				Index:       idxNum,
				ObjectLevel: inferUDFLevel(m[1]),
				SourceFile:  ent.Name(),
				SourceLine:  i + 1,
				XMLTag:      "UDF:" + m[1],
			}
			key := strings.ToLower(entry.Name)
			if prev, exists := seen[key]; exists {
				if !strings.EqualFold(prev.DataType, entry.DataType) || prev.Index != entry.Index {
					reg.Conflicts = append(reg.Conflicts, fmt.Sprintf(
						"UDF %s conflict: %s:%d (%s:%d) vs %s:%d (%s:%d)",
						entry.Name, prev.SourceFile, prev.SourceLine, prev.DataType, prev.Index,
						entry.SourceFile, entry.SourceLine, entry.DataType, entry.Index,
					))
				}
				continue
			}
			seen[key] = entry
		}
	}
	for _, e := range seen {
		reg.UDFs = append(reg.UDFs, e)
	}
	sort.Slice(reg.UDFs, func(i, j int) bool {
		if reg.UDFs[i].SourceFile != reg.UDFs[j].SourceFile {
			return reg.UDFs[i].SourceFile < reg.UDFs[j].SourceFile
		}
		return reg.UDFs[i].Name < reg.UDFs[j].Name
	})
	return reg, nil
}

// generateSyncUDFExportTDL emits a read-only helper TDL exposing every verified UDF without altering books.
func generateSyncUDFExportTDL(reg UDFRegistryFile) string {
	var b strings.Builder
	b.WriteString(";; Auto-generated read-only Munimji UDF export helper (v2.0.0)\n")
	b.WriteString(";; Never modifies Tally vouchers or masters; load alongside existing Spice House TDLs.\n\n")
	b.WriteString("[Collection: MunimjiVchUDFExport]\n")
	b.WriteString("    Type     : Voucher\n")
	b.WriteString("    Fetch    : GUID, MasterID, AlterID, Date, VoucherTypeName, VoucherNumber, PartyLedgerName, Amount, IsCancelled, IsOptional\n")
	for _, u := range reg.UDFs {
		if strings.HasPrefix(u.ObjectLevel, "Voucher") || u.ObjectLevel == "InventoryEntry" {
			b.WriteString(fmt.Sprintf("    Fetch    : %s\n", u.Name))
		}
	}
	b.WriteString("\n[Collection: MunimjiLedgerUDFExport]\n")
	b.WriteString("    Type     : Ledger\n")
	b.WriteString("    Fetch    : Name, Parent, ClosingBalance, PartyGSTIN\n")
	for _, u := range reg.UDFs {
		if strings.Contains(strings.ToLower(u.ObjectLevel), "ledger") {
			b.WriteString(fmt.Sprintf("    Fetch    : %s\n", u.Name))
		}
	}
	return b.String()
}

func tdlRegistryHandler(w http.ResponseWriter, r *http.Request) {
	regPath := filepath.Join(privateDir(), "udf_registry.json")
	if b, err := os.ReadFile(regPath); err == nil {
		var reg UDFRegistryFile
		if json.Unmarshal(b, &reg) == nil {
			writeJSON(w, map[string]interface{}{"ok": true, "source": "scanned", "registry": reg})
			return
		}
	}
	seedPath := filepath.Join(BASE_DIR, "config", "udf_registry_seed.json")
	if b, err := os.ReadFile(seedPath); err == nil {
		var raw map[string]interface{}
		if json.Unmarshal(b, &raw) == nil {
			writeJSON(w, map[string]interface{}{"ok": true, "source": "seed", "registry": raw})
			return
		}
	}
	writeJSON(w, map[string]interface{}{"ok": true, "source": "builtin_names", "udfs": fieldsWanted})
}

func tdlScanHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST only", http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Folder) == "" {
		http.Error(w, "Provide {\"folder\": \"C:\\path\\to\\tdls\"}", http.StatusBadRequest)
		return
	}
	reg, err := scanTDLFolder(strings.TrimSpace(body.Folder))
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	outDir := privateDir()
	_ = os.MkdirAll(filepath.Join(outDir, "tdl_helpers"), 0o700)
	if len(reg.Conflicts) == 0 {
		if b, err := json.MarshalIndent(reg, "", "  "); err == nil {
			_ = writeFileAtomic(filepath.Join(outDir, "udf_registry.json"), b)
		}
		_ = writeFileAtomic(filepath.Join(outDir, "tdl_helpers", "sync_udf_export.tdl"), []byte(generateSyncUDFExportTDL(reg)))
	}
	writeJSON(w, map[string]interface{}{"ok": len(reg.Conflicts) == 0, "registry": reg})
}
