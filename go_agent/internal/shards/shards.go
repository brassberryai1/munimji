// Package shards stores vouchers in per-FY shards and builds SHA-256 checksummed gzip archives.
package shards

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
)

type ShardMeta struct {
	FYLabel      string `json:"fy_label"`
	VoucherCount int    `json:"voucher_count"`
	ArchivePath  string `json:"archive_path,omitempty"`
	SHA256       string `json:"sha256,omitempty"`
	Status       string `json:"status"`
	UpdatedAt    string `json:"updated_at"`
}

type Store struct {
	mu       sync.RWMutex
	dir      string
	vouchers map[string]map[string]tallyxml.Voucher // fy -> guid -> voucher
	meta     map[string]ShardMeta
}

func New(dataDir string) (*Store, error) {
	if err := os.MkdirAll(filepath.Join(dataDir, "archives"), 0o755); err != nil {
		return nil, err
	}
	return &Store{
		dir:      dataDir,
		vouchers: map[string]map[string]tallyxml.Voucher{},
		meta:     map[string]ShardMeta{},
	}, nil
}

func (s *Store) UpsertVoucher(v tallyxml.Voucher) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	fy := v.FY
	if fy == "" {
		fy = "UNASSIGNED"
	}
	bucket, ok := s.vouchers[fy]
	if !ok {
		bucket = map[string]tallyxml.Voucher{}
		s.vouchers[fy] = bucket
	}
	bucket[v.GUID] = v
	m := s.meta[fy]
	m.FYLabel = fy
	m.VoucherCount = len(bucket)
	if m.Status == "" {
		m.Status = "active"
	}
	m.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	s.meta[fy] = m
	return fy
}

func (s *Store) ListVouchers(fy string) []tallyxml.Voucher {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []tallyxml.Voucher
	for k, bucket := range s.vouchers {
		if fy != "" && k != fy {
			continue
		}
		for _, v := range bucket {
			out = append(out, v)
		}
	}
	return out
}

func (s *Store) ListShards() []ShardMeta {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ShardMeta, 0, len(s.meta))
	for _, m := range s.meta {
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].FYLabel > out[j].FYLabel })
	return out
}

func (s *Store) Archive(fy string) (ShardMeta, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	vList := make([]tallyxml.Voucher, 0, len(s.vouchers[fy]))
	for _, v := range s.vouchers[fy] {
		vList = append(vList, v)
	}
	payload, err := json.Marshal(map[string]any{
		"fy":            fy,
		"archived_at":   time.Now().UTC().Format(time.RFC3339),
		"voucher_count": len(vList),
		"vouchers":      vList,
	})
	if err != nil {
		return ShardMeta{}, err
	}
	outPath := filepath.Join(s.dir, "archives", fy+"_archive.json.gz")
	f, err := os.Create(outPath)
	if err != nil {
		return ShardMeta{}, err
	}
	gz := gzip.NewWriter(f)
	if _, err := gz.Write(payload); err != nil {
		_ = gz.Close()
		_ = f.Close()
		return ShardMeta{}, err
	}
	if err := gz.Close(); err != nil {
		_ = f.Close()
		return ShardMeta{}, err
	}
	if err := f.Close(); err != nil {
		return ShardMeta{}, err
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return ShardMeta{}, err
	}
	sum := sha256.Sum256(raw)
	m := ShardMeta{
		FYLabel:      fy,
		VoucherCount: len(vList),
		ArchivePath:  outPath,
		SHA256:       hex.EncodeToString(sum[:]),
		Status:       "archived",
		UpdatedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	s.meta[fy] = m
	return m, nil
}
