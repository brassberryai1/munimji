//go:build !console

package main

import (
	"compress/gzip"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FYShardMeta summarizes one financial-year compressed archive on disk.
type FYShardMeta struct {
	FY        string `json:"fy"`
	Vouchers  int    `json:"vouchers"`
	Bytes     int64  `json:"bytes"`
	UpdatedAt string `json:"updated_at"`
	File      string `json:"file"`
}

func fyOfDateISO(dateISO string) string {
	d := strings.TrimSpace(dateISO)
	if len(d) < 7 {
		return "unknown"
	}
	y, err1 := strconv.Atoi(d[0:4])
	m, err2 := strconv.Atoi(d[5:7])
	if err1 != nil || err2 != nil || m < 1 || m > 12 {
		return "unknown"
	}
	if m >= 4 {
		return fmt.Sprintf("%04d-%02d", y, (y+1)%100)
	}
	return fmt.Sprintf("%04d-%02d", y-1, y%100)
}

func fyShardDir() string {
	return filepath.Join(privateDir(), "fy_shards")
}

func fyShardPath(fy string) string {
	safe := strings.NewReplacer("/", "-", "..", "", "\\", "-").Replace(strings.TrimSpace(fy))
	if safe == "" {
		safe = "unknown"
	}
	return filepath.Join(fyShardDir(), "vouchers-"+safe+".json.gz")
}

// saveFYShards partitions vouchers by Indian Financial Year (Apr 1 - Mar 31) into gzipped JSON shards.
func saveFYShards(vs []VoucherFull) ([]FYShardMeta, error) {
	dir := fyShardDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	groups := map[string][]VoucherFull{}
	for _, v := range vs {
		fy := fyOfDateISO(v.DateISO)
		groups[fy] = append(groups[fy], v)
	}
	fys := make([]string, 0, len(groups))
	for fy := range groups {
		fys = append(fys, fy)
	}
	sort.Strings(fys)
	var metas []FYShardMeta
	now := time.Now().Format("2006-01-02 15:04")
	for _, fy := range fys {
		p := fyShardPath(fy)
		tmp := p + ".tmp"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			return metas, err
		}
		gw := gzip.NewWriter(f)
		encErr := json.NewEncoder(gw).Encode(groups[fy])
		closeG := gw.Close()
		closeF := f.Close()
		if encErr != nil {
			_ = os.Remove(tmp)
			return metas, encErr
		}
		if closeG != nil || closeF != nil {
			_ = os.Remove(tmp)
			if closeG != nil {
				return metas, closeG
			}
			return metas, closeF
		}
		if err := os.Rename(tmp, p); err != nil {
			return metas, err
		}
		var sz int64
		if stInfo, err := os.Stat(p); err == nil {
			sz = stInfo.Size()
		}
		metas = append(metas, FYShardMeta{
			FY:        fy,
			Vouchers:  len(groups[fy]),
			Bytes:     sz,
			UpdatedAt: now,
			File:      filepath.Base(p),
		})
	}
	if b, err := json.MarshalIndent(metas, "", "  "); err == nil {
		_ = writeFileAtomic(filepath.Join(dir, "index.json"), b)
	}
	return metas, nil
}

func loadFYShards(fy string) ([]VoucherFull, error) {
	p := fyShardPath(fy)
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	gr, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer gr.Close()
	var out []VoucherFull
	if err := json.NewDecoder(gr).Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func fyShardsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		vs := loadVouchers()
		metas, err := saveFYShards(vs)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "shards": metas})
		return
	}
	if fy := strings.TrimSpace(r.URL.Query().Get("fy")); fy != "" {
		vs, err := loadFYShards(fy)
		if err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "fy": fy, "count": len(vs), "vouchers": vs})
		return
	}
	b, err := os.ReadFile(filepath.Join(fyShardDir(), "index.json"))
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": true, "shards": []FYShardMeta{}})
		return
	}
	var metas []FYShardMeta
	_ = json.Unmarshal(b, &metas)
	writeJSON(w, map[string]interface{}{"ok": true, "shards": metas})
}
