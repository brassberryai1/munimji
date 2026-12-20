// Package staging enforces the mandatory two-phase Mobile -> PC Confirm -> TallyPrime gate.
package staging

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/brassberrynine/munimji/go_agent/internal/tallyxml"
)

type Status string

const (
	StatusMobileDraft   Status = "MOBILE_DRAFT"
	StatusPCPending     Status = "PC_PENDING"
	StatusOwnerApproved Status = "OWNER_APPROVED"
	StatusTallyImported Status = "TALLY_IMPORTED"
	StatusTallyError    Status = "TALLY_ERROR"
	StatusRejected      Status = "REJECTED"
)

type Item struct {
	ClientTxID    string                `json:"client_tx_id"`
	CompanyName   string                `json:"company_name"`
	Status        Status                `json:"status"`
	Voucher       tallyxml.Voucher      `json:"voucher"`
	TallyResponse tallyxml.ImportResult `json:"tally_response"`
	UpdatedAt     string                `json:"updated_at"`
}

type Gate struct {
	mu    sync.Mutex
	items map[string]*Item
}

func NewGate() *Gate {
	return &Gate{items: map[string]*Item{}}
}

func (g *Gate) Submit(clientTxID, companyName string, v tallyxml.Voucher, readyForPC bool) (*Item, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if clientTxID == "" {
		return nil, errors.New("client_tx_id is required")
	}
	var dr, cr int64
	for _, le := range v.LedgerEntries {
		if le.AmountPaise < 0 {
			dr += -le.AmountPaise
		} else {
			cr += le.AmountPaise
		}
	}
	if len(v.LedgerEntries) > 0 && (dr-cr > 1 || cr-dr > 1) {
		return nil, fmt.Errorf("double-entry mismatch: dr=%d cr=%d", dr, cr)
	}
	v.DrTotalPaise = dr
	v.CrTotalPaise = cr
	v.RemoteID = tallyxml.DeterministicRemoteID(companyName, v.VoucherType, v.VoucherNumber, v.Date, clientTxID)
	st := StatusMobileDraft
	if readyForPC {
		st = StatusPCPending
	}
	it := &Item{
		ClientTxID:  clientTxID,
		CompanyName: companyName,
		Status:      st,
		Voucher:     v,
		UpdatedAt:   time.Now().UTC().Format(time.RFC3339),
	}
	g.items[clientTxID] = it
	return it, nil
}

func (g *Gate) ConfirmAndPush(clientTxID string, ownerApproved, backupConfirmed bool, sender func(string) ([]byte, error)) (*Item, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !ownerApproved {
		return nil, errors.New("owner approval on PC is mandatory before TallyPrime import")
	}
	if !backupConfirmed {
		return nil, errors.New("backup confirmation required before TallyPrime import")
	}
	it, ok := g.items[clientTxID]
	if !ok {
		return nil, fmt.Errorf("staging item %q not found", clientTxID)
	}
	if it.Status == StatusMobileDraft {
		return nil, errors.New("cannot push MOBILE_DRAFT directly; transition to PC_PENDING first")
	}
	if it.Status == StatusTallyImported || it.Status == StatusRejected {
		return nil, fmt.Errorf("item in status %s cannot be re-pushed", it.Status)
	}
	it.Status = StatusOwnerApproved
	xmlPayload, err := tallyxml.BuildImportVoucherXML(it.CompanyName, it.Voucher)
	if err != nil {
		return nil, err
	}
	rawResp, err := sender(xmlPayload)
	if err != nil {
		it.Status = StatusTallyError
		it.TallyResponse = tallyxml.ImportResult{OK: false, Errors: 1, LineErrors: []string{err.Error()}}
		it.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		return it, nil
	}
	res := tallyxml.ParseImportResponse(rawResp)
	it.TallyResponse = res
	if res.OK {
		it.Status = StatusTallyImported
	} else {
		it.Status = StatusTallyError
	}
	it.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	return it, nil
}
