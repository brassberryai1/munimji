// Package tdl scans .tdl/.txt files for [System: UDF] declarations while preserving exact spellings.
package tdl

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type UDF struct {
	Name          string `json:"name"`
	SourceFile    string `json:"source_file"`
	DataType      string `json:"data_type"`
	Index         *int   `json:"index"`
	IndexVerified bool   `json:"index_verified"`
	ObjectLevel   string `json:"object_level"`
	XMLTag        string `json:"xml_tag"`
	Purpose       string `json:"purpose,omitempty"`
}

type Conflict struct {
	UDFName string `json:"udf_name"`
	First   UDF    `json:"first"`
	Second  UDF    `json:"second"`
}

type ScanResult struct {
	ScannedFiles []string   `json:"scanned_files"`
	UDFCount     int        `json:"udf_count"`
	Conflicts    []Conflict `json:"conflicts"`
	UDFs         []UDF      `json:"udfs"`
}

var (
	sysUDFRe  = regexp.MustCompile(`(?i)^\s*\[\s*System\s*:\s*UDF\s*\]`)
	sectionRe = regexp.MustCompile(`^\s*\[`)
	declRe    = regexp.MustCompile(`(?i)^\s*([A-Za-z_][A-Za-z0-9_]*)\s*:\s*(String|Number|Amount|Date|Logical|Aggregate|Rate|Quantity)\s*:\s*(\d+)`)
)

func LoadRegistry(path string) ([]UDF, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc struct {
		UDFs []UDF `json:"udfs"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		return nil, err
	}
	return doc.UDFs, nil
}

func ScanFolder(folder string) (ScanResult, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return ScanResult{}, err
	}
	res := ScanResult{UDFs: []UDF{}, Conflicts: []Conflict{}, ScannedFiles: []string{}}
	seen := map[string]UDF{}
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(ent.Name()))
		if ext != ".tdl" && ext != ".txt" {
			continue
		}
		res.ScannedFiles = append(res.ScannedFiles, ent.Name())
		b, err := os.ReadFile(filepath.Join(folder, ent.Name()))
		if err != nil {
			continue
		}
		inUDF := false
		for _, rawLine := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
			line := strings.SplitN(rawLine, ";", 2)[0]
			if sysUDFRe.MatchString(line) {
				inUDF = true
				continue
			}
			if sectionRe.MatchString(line) {
				inUDF = false
				continue
			}
			if !inUDF {
				continue
			}
			m := declRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			idx, _ := strconv.Atoi(m[3])
			u := UDF{
				Name:          m[1],
				SourceFile:    ent.Name(),
				DataType:      m[2],
				Index:         &idx,
				IndexVerified: true,
				ObjectLevel:   "Voucher",
				XMLTag:        "UDF:" + m[1] + ".LIST",
			}
			if prev, exists := seen[u.Name]; exists {
				if !strings.EqualFold(prev.DataType, u.DataType) || (prev.Index != nil && *prev.Index != idx) {
					res.Conflicts = append(res.Conflicts, Conflict{UDFName: u.Name, First: prev, Second: u})
				}
			} else {
				seen[u.Name] = u
				res.UDFs = append(res.UDFs, u)
			}
		}
	}
	res.UDFCount = len(res.UDFs)
	return res, nil
}
