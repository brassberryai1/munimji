//go:build !console

package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

//go:embed config/business_types_config.json
var embeddedBusinessTypesJSON []byte

type LegalConstitution struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Reg01Note string `json:"reg01_note,omitempty"`
}

type GSTRegCategory struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	InvoiceTitle string `json:"invoice_title"`
	ITCAllowed   bool   `json:"itc_allowed"`
	GSTR1Enabled bool   `json:"gstr1_enabled"`
	ExtraField   string `json:"extra_field,omitempty"`
	Note         string `json:"note,omitempty"`
}

type IndustryProfile struct {
	ID                  string   `json:"id"`
	Group               string   `json:"group"`
	Label               string   `json:"label"`
	IsSpiceHouseDefault bool     `json:"is_spice_house_default,omitempty"`
	Reg01Tags           []string `json:"reg01_tags"`
	InventoryMode       string   `json:"inventory_mode"`
	TaxCodeDefault      string   `json:"tax_code_default"`
	VouchersEnabled     []string `json:"vouchers_enabled"`
	Modules             []string `json:"modules"`
	Reports             []string `json:"reports"`
	PrintTemplates      []string `json:"print_templates"`
	UDFRegistryRef      string   `json:"udf_registry_ref,omitempty"`
	TypicalGSTNote      string   `json:"typical_gst_note,omitempty"`
	Note                string   `json:"note,omitempty"`
}

type BusinessTypesConfig struct {
	SchemaVersion           string              `json:"schema_version"`
	UpdatedDate             string              `json:"updated_date"`
	StatutoryNote           string              `json:"statutory_note"`
	DefaultCompanyPreset    string              `json:"default_company_preset"`
	SupportsMultiActivity   bool                `json:"supports_multi_activity_hybrid"`
	LegalConstitutions      []LegalConstitution `json:"legal_constitutions"`
	GSTRegistrationCat      []GSTRegCategory    `json:"gst_registration_categories"`
	GSTReg01ActivityTags    []string            `json:"gst_reg01_activity_tags"`
	IndustryProfiles        []IndustryProfile   `json:"industry_profiles"`
}

type ProfileOverrides struct {
	Modules  []string `json:"modules,omitempty"`
	Vouchers []string `json:"vouchers,omitempty"`
}

type CompanyBusinessProfile struct {
	PrimaryProfileID     string           `json:"primaryProfileId"`
	AdditionalProfileIDs []string         `json:"additionalProfileIds,omitempty"`
	HybridMode           bool             `json:"hybridMode,omitempty"`
	Constitution         string           `json:"constitution"`
	GSTCategory          string           `json:"gstCategory"`
	Reg01ActivityTags    []string         `json:"reg01ActivityTags,omitempty"`
	EnabledOverrides     ProfileOverrides `json:"enabledOverrides,omitempty"`
	DisabledOverrides    ProfileOverrides `json:"disabledOverrides,omitempty"`
}

type ResolvedBusinessProfile struct {
	Profile          CompanyBusinessProfile `json:"profile"`
	InvoiceTitle     string                 `json:"invoice_title"`
	ITCAllowed       bool                   `json:"itc_allowed"`
	GSTR1Enabled     bool                   `json:"gstr1_enabled"`
	InventoryEnabled bool                   `json:"inventory_enabled"`
	Vouchers         []string               `json:"vouchers"`
	Modules          []string               `json:"modules"`
	Reports          []string               `json:"reports"`
	PrintTemplates   []string               `json:"print_templates"`
}

func loadBusinessTypesConfig() (BusinessTypesConfig, error) {
	var cfg BusinessTypesConfig
	raw := embeddedBusinessTypesJSON
	overridePath := filepath.Join(BASE_DIR, "config", "business_types_config.json")
	if b, err := os.ReadFile(overridePath); err == nil && len(b) > 0 {
		raw = b
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return cfg, fmt.Errorf("business_types_config.json parse error: %w", err)
	}
	return cfg, nil
}

func defaultSpiceHouseProfile() CompanyBusinessProfile {
	return CompanyBusinessProfile{
		PrimaryProfileID:  "trading_wholesale_spices",
		Constitution:      "proprietorship",
		GSTCategory:       "regular",
		Reg01ActivityTags: []string{"Wholesale Business", "Warehouse / Depot"},
	}
}

func mergeSortedSet(base, add, remove []string) []string {
	set := map[string]bool{}
	for _, x := range base {
		if t := strings.TrimSpace(x); t != "" {
			set[t] = true
		}
	}
	for _, x := range add {
		if t := strings.TrimSpace(x); t != "" {
			set[t] = true
		}
	}
	for _, x := range remove {
		delete(set, strings.TrimSpace(x))
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func resolveBusinessProfile(cfg BusinessTypesConfig, p CompanyBusinessProfile) ResolvedBusinessProfile {
	byID := map[string]IndustryProfile{}
	for _, pr := range cfg.IndustryProfiles {
		byID[pr.ID] = pr
	}
	selectedIDs := []string{p.PrimaryProfileID}
	if p.HybridMode {
		selectedIDs = append(selectedIDs, p.AdditionalProfileIDs...)
	}
	var vchs, mods, reps, prints []string
	invEnabled := false
	matched := 0
	for _, id := range selectedIDs {
		pr, ok := byID[id]
		if !ok {
			continue
		}
		matched++
		vchs = append(vchs, pr.VouchersEnabled...)
		mods = append(mods, pr.Modules...)
		reps = append(reps, pr.Reports...)
		prints = append(prints, pr.PrintTemplates...)
		if !strings.HasPrefix(strings.ToLower(pr.InventoryMode), "none") {
			invEnabled = true
		}
	}
	if matched == 0 {
		if def, ok := byID[cfg.DefaultCompanyPreset]; ok {
			vchs = append(vchs, def.VouchersEnabled...)
			mods = append(mods, def.Modules...)
			reps = append(reps, def.Reports...)
			prints = append(prints, def.PrintTemplates...)
			invEnabled = !strings.HasPrefix(strings.ToLower(def.InventoryMode), "none")
		}
	}
	res := ResolvedBusinessProfile{
		Profile:          p,
		InvoiceTitle:     "Tax Invoice",
		ITCAllowed:       true,
		GSTR1Enabled:     true,
		InventoryEnabled: invEnabled,
		Vouchers:         mergeSortedSet(vchs, p.EnabledOverrides.Vouchers, p.DisabledOverrides.Vouchers),
		Modules:          mergeSortedSet(mods, p.EnabledOverrides.Modules, p.DisabledOverrides.Modules),
		Reports:          mergeSortedSet(reps, nil, nil),
		PrintTemplates:   mergeSortedSet(prints, nil, nil),
	}
	for _, gc := range cfg.GSTRegistrationCat {
		if gc.ID == p.GSTCategory {
			res.InvoiceTitle = gc.InvoiceTitle
			res.ITCAllowed = gc.ITCAllowed
			res.GSTR1Enabled = gc.GSTR1Enabled
			break
		}
	}
	return res
}

func businessProfilePath() string {
	return filepath.Join(privateDir(), "business-profile.json")
}

func loadSavedBusinessProfile() CompanyBusinessProfile {
	b, err := os.ReadFile(businessProfilePath())
	if err != nil {
		return defaultSpiceHouseProfile()
	}
	var p CompanyBusinessProfile
	if json.Unmarshal(b, &p) != nil || strings.TrimSpace(p.PrimaryProfileID) == "" {
		return defaultSpiceHouseProfile()
	}
	return p
}

func saveBusinessProfile(p CompanyBusinessProfile) error {
	if strings.TrimSpace(p.PrimaryProfileID) == "" {
		return fmt.Errorf("primaryProfileId is required")
	}
	if err := os.MkdirAll(filepath.Dir(businessProfilePath()), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(businessProfilePath(), b)
}

func businessTypesCatalogHandler(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadBusinessTypesConfig()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	writeJSON(w, map[string]interface{}{"ok": true, "catalog": cfg})
}

func businessProfileHandler(w http.ResponseWriter, r *http.Request) {
	cfg, err := loadBusinessTypesConfig()
	if err != nil {
		writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
		return
	}
	if r.Method == http.MethodPost {
		var p CompanyBusinessProfile
		if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if err := saveBusinessProfile(p); err != nil {
			writeJSON(w, map[string]interface{}{"ok": false, "error": err.Error()})
			return
		}
		writeJSON(w, map[string]interface{}{"ok": true, "resolved": resolveBusinessProfile(cfg, p)})
		return
	}
	p := loadSavedBusinessProfile()
	writeJSON(w, map[string]interface{}{"ok": true, "resolved": resolveBusinessProfile(cfg, p)})
}
