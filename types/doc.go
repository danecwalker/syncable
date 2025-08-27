package types

import (
	"encoding/json"

	"github.com/danecwalker/syncable/clocks"
)

type ErrorResponse struct {
	Error   string `json:"error"`
	Request string `json:"request_id,omitempty"`
}

type Record struct {
	ID         string                         `json:"id"`
	Collection string                         `json:"collection"`
	Tenant     string                         `json:"tenant"`
	LSN        uint64                         `json:"lsn"`
	Fields     map[string]clocks.HLCTimeStamp `json:"_fields"`
	Document   json.RawMessage                `json:"doc"`
	Deleted    bool                           `json:"deleted"`
}

type Mutation struct {
	OpID    string              `json:"id"`
	Actor   string              `json:"actor"`
	Path    string              `json:"path"`
	Delta   json.RawMessage     `json:"value"`
	Deleted bool                `json:"deleted"`
	HLC     clocks.HLCTimeStamp `json:"hlc"`
}

type PushRequest struct {
	ID         string     `json:"id"`
	Collection string     `json:"collection"`
	Tenant     string     `json:"tenant"`
	Mutations  []Mutation `json:"mutations"`
	LSN        uint64     `json:"lsn"`
	// Optional: client/device identity (useful for audits)
	ClientID string `json:"client_id,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

type PushResponse struct {
	AckMutations []string `json:"ack_mutations"`
	Rejections   []string `json:"rejections"`
	LSN          uint64   `json:"lsn"`
}

type PullRequest struct {
	Collections []string `json:"collections"`
	Tenant      string   `json:"tenant"`
	LSN         uint64   `json:"lsn"`
	Limit       uint64   `json:"limit"`
}

type PullResponse struct {
	Records []*Record `json:"records"`
	LSN     uint64    `json:"lsn"`
	HasMore bool      `json:"has_more"`
}
