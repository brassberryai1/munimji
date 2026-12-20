// Package profiles loads the 31 industry presets and hybrid multi-business config.
package profiles

import (
	"encoding/json"
	"fmt"
	"os"
	"sync"
	"time"
)

type HybridMode struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Enables []string `json:"enables"`
}

type Preset struct {
	ID                string          `json:"id"`
	Name              string          `json:"name"`
	Category          string          `json:"category"`
	DefaultHSNSAC     string          `json:"default_hsn_sac"`
	DefaultGSTRatePct float64         `json:"default_gst_rate_pct"`
	Units             []string        `json:"units"`
	RecommendedUDFs   []string        `json:"recommended_udfs"`
	Features          map[string]bool `json:"features"`
	Summary           string          `json:"summary"`
}

type Config struct {
	ConfigVersion       string       `json:"config_version"`
	DefaultPreset       string       `json:"default_preset"`
	HybridActivityModes []HybridMode `json:"hybrid_activity_modes"`
	Presets             []Preset     `json:"presets"`
}

type ActiveProfile struct {
	CompanyName    string   `json:"company_name"`
	GSTIN          string   `json:"gstin"`
	StateCode      string   `json:"state_code"`
	BooksFrom      string   `json:"books_from"`
	PresetID       string   `json:"preset_id"`
	HybridModes    []string `json:"hybrid_modes"`
	EnabledModules []string `json:"enabled_modules"`
	UpdatedAt      string   `json:"updated_at"`
}

type Engine struct {
	mu     sync.RWMutex
	cfg    Config
	active *ActiveProfile
}

func Load(path string) (*Engine, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var cfg Config
	if err := json.Unmarshal(b, &cfg); err != nil {
		return nil, err
	}
	return &Engine{cfg: cfg}, nil
}

func (e *Engine) List() map[string]any {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return map[string]any{
		"config_version":        e.cfg.ConfigVersion,
		"default_preset":        e.cfg.DefaultPreset,
		"preset_count":          len(e.cfg.Presets),
		"hybrid_activity_modes": e.cfg.HybridActivityModes,
		"presets":               e.cfg.Presets,
		"active_profile":        e.active,
	}
}

func (e *Engine) Apply(companyName, presetID, gstin, stateCode, booksFrom string, hybridModes []string) (*ActiveProfile, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	var found *Preset
	for i := range e.cfg.Presets {
		if e.cfg.Presets[i].ID == presetID {
			found = &e.cfg.Presets[i]
			break
		}
	}
	if found == nil {
		return nil, fmt.Errorf("unknown preset_id %q", presetID)
	}
	mods := map[string]bool{}
	for k, v := range found.Features {
		if v {
			mods[k] = true
		}
	}
	for _, mid := range hybridModes {
		valid := false
		for _, hm := range e.cfg.HybridActivityModes {
			if hm.ID == mid {
				valid = true
				for _, en := range hm.Enables {
					mods[en] = true
				}
			}
		}
		if !valid {
			return nil, fmt.Errorf("unknown hybrid_mode %q", mid)
		}
	}
	enabled := make([]string, 0, len(mods))
	for k := range mods {
		enabled = append(enabled, k)
	}
	if stateCode == "" {
		stateCode = "24"
	}
	if booksFrom == "" {
		booksFrom = "20200401"
	}
	prof := &ActiveProfile{
		CompanyName:    companyName,
		GSTIN:          gstin,
		StateCode:      stateCode,
		BooksFrom:      booksFrom,
		PresetID:       presetID,
		HybridModes:    hybridModes,
		EnabledModules: enabled,
		UpdatedAt:      time.Now().UTC().Format(time.RFC3339),
	}
	e.active = prof
	return prof, nil
}
