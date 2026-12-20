// Package api serves all 11 MunimJi v2.1.0 Go backend endpoints plus health & CORS.
package api

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"time"

	"github.com/brassberrynine/munimji/go_agent/internal/brs"
	"github.com/brassberrynine/munimji/go_agent/internal/profiles"
	"github.com/brassberrynine/munimji/go_agent/internal/reports"
	"github.com/brassberrynine/munimji/go_agent/internal/shards"
	"github.com/brassberrynine/munimji/go_agent/internal/staging"
	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
	"github.com/brassberrynine/munimji/go_agent/internal/tdl"
)

const Version = "2.1.0"

type Server struct {
	Profiles   *profiles.Engine
	Shards     *shards.Store
	Gate       *staging.Gate
	ConfigDir  string
	TDLDir     string
	TallyURL   string
	SenderFunc func(xmlPayload string) ([]byte, error)
}

func NewServer(dataDir, configDir, tdlDir, tallyURL string) (*Server, error) {
	pe, err := profiles.Load(filepath.Join(configDir, "business_types_config.json"))
	if err != nil {
		return nil, err
	}
	st, err := shards.New(dataDir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		Profiles:  pe,
		Shards:    st,
		Gate:      staging.NewGate(),
		ConfigDir: configDir,
		TDLDir:    tdlDir,
		TallyURL:  tallyURL,
	}
	s.SenderFunc = func(payload string) ([]byte, error) {
		client := &http.Client{Timeout: 60 * time.Second}
		resp, err := client.Post(s.TallyURL, "application/xml", bytes.NewBufferString(payload))
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		return io.ReadAll(resp.Body)
	}
	return s, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func (s *Server) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("OPTIONS /", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": Version, "engine": "go_int64_paise_v2.1"})
	})
	// 1. GET /api/v2/business-profiles
	mux.HandleFunc("GET /api/v2/business-profiles", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, s.Profiles.List())
	})
	// 2. POST /api/v2/business-profiles/apply
	mux.HandleFunc("POST /api/v2/business-profiles/apply", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			CompanyName string   `json:"company_name"`
			PresetID    string   `json:"preset_id"`
			GSTIN       string   `json:"gstin"`
			StateCode   string   `json:"state_code"`
			BooksFrom   string   `json:"books_from"`
			HybridModes []string `json:"hybrid_modes"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		prof, err := s.Profiles.Apply(req.CompanyName, req.PresetID, req.GSTIN, req.StateCode, req.BooksFrom, req.HybridModes)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, prof)
	})
	// 3. POST /api/v2/tdl/scan
	mux.HandleFunc("POST /api/v2/tdl/scan", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Folder string `json:"folder"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		folder := req.Folder
		if folder == "" {
			folder = s.TDLDir
		}
		res, err := tdl.ScanFolder(folder)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		code := http.StatusOK
		if len(res.Conflicts) > 0 {
			code = http.StatusConflict
		}
		writeJSON(w, code, res)
	})
	// 4. GET /api/v2/tdl/registry
	mux.HandleFunc("GET /api/v2/tdl/registry", func(w http.ResponseWriter, r *http.Request) {
		udfs, err := tdl.LoadRegistry(filepath.Join(s.ConfigDir, "udf_registry.json"))
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"version": Version, "count": len(udfs), "udfs": udfs})
	})
	// 5. GET /api/v2/reports/gstr1
	mux.HandleFunc("GET /api/v2/reports/gstr1", func(w http.ResponseWriter, r *http.Request) {
		fy := r.URL.Query().Get("fy")
		st := r.URL.Query().Get("state_code")
		if st == "" {
			st = "24"
		}
		writeJSON(w, http.StatusOK, reports.BuildGSTR1(s.Shards.ListVouchers(fy), st))
	})
	// 6. GET /api/v2/reports/pnl-trading
	mux.HandleFunc("GET /api/v2/reports/pnl-trading", func(w http.ResponseWriter, r *http.Request) {
		fy := r.URL.Query().Get("fy")
		cs, _ := strconv.ParseInt(r.URL.Query().Get("closing_stock_paise"), 10, 64)
		writeJSON(w, http.StatusOK, reports.BuildPnLAndTrading(s.Shards.ListVouchers(fy), cs))
	})
	// 7. GET /api/v2/reports/trial-balance
	mux.HandleFunc("GET /api/v2/reports/trial-balance", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, reports.BuildTrialBalance(s.Shards.ListVouchers(r.URL.Query().Get("fy"))))
	})
	// 8. POST /api/v2/brs/reconcile
	mux.HandleFunc("POST /api/v2/brs/reconcile", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AccountName  string `json:"account_name"`
			CSVText      string `json:"csv_text"`
			FY           string `json:"fy"`
			OpeningPaise *int64 `json:"opening_paise"`
			ClosingPaise *int64 `json:"closing_paise"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		out, err := brs.Reconcile(req.CSVText, req.AccountName, s.Shards.ListVouchers(req.FY), req.OpeningPaise, req.ClosingPaise)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, out)
	})
	// 9. GET /api/v2/shards
	mux.HandleFunc("GET /api/v2/shards", func(w http.ResponseWriter, r *http.Request) {
		sh := s.Shards.ListShards()
		writeJSON(w, http.StatusOK, map[string]any{"count": len(sh), "shards": sh})
	})
	// 10. POST /api/v2/shards/archive
	mux.HandleFunc("POST /api/v2/shards/archive", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			FYLabel string `json:"fy_label"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.FYLabel == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "fy_label required"})
			return
		}
		meta, err := s.Shards.Archive(req.FYLabel)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, meta)
	})
	// 11. POST /api/v2/staging/confirm
	mux.HandleFunc("POST /api/v2/staging/confirm", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ClientTxID      string `json:"client_tx_id"`
			OwnerApproved   bool   `json:"owner_approved"`
			BackupConfirmed bool   `json:"backup_confirmed"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		it, err := s.Gate.ConfirmAndPush(req.ClientTxID, req.OwnerApproved, req.BackupConfirmed, s.SenderFunc)
		if err != nil {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": err.Error()})
			return
		}
		code := http.StatusOK
		if it.Status != staging.StatusTallyImported {
			code = http.StatusUnprocessableEntity
		}
		writeJSON(w, code, it)
	})
	// Helper submit endpoint
	mux.HandleFunc("POST /api/v2/staging/submit", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ClientTxID  string           `json:"client_tx_id"`
			CompanyName string           `json:"company_name"`
			ReadyForPC  bool             `json:"ready_for_pc"`
			Voucher     tallyxml.Voucher `json:"voucher"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		it, err := s.Gate.Submit(req.ClientTxID, req.CompanyName, req.Voucher, req.ReadyForPC)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusCreated, it)
	})
	return mux
}
