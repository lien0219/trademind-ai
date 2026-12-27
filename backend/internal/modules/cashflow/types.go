// Package cashflow projects verified AR/AP events. It never initiates a payment.
package cashflow

import (
	"time"

	"github.com/google/uuid"
)

type Query struct {
	Start, End, Basis, Interval, Currency, Direction, Platform, Group string
	Shop, Supplier, Warehouse                                         uuid.UUID
	View                                                              string
	Page, Size                                                        int
}

type Report struct {
	AsOf       time.Time  `json:"asOf"`
	Start      string     `json:"start"`
	End        string     `json:"end"`
	Basis      string     `json:"basis"`
	Enterprise bool       `json:"enterprise"`
	Currencies []*Summary `json:"currencies"`
	Groups     []*Group   `json:"groups"`
	Rows       []Detail   `json:"rows"`
	Total      int        `json:"total"`
}

type Amounts struct {
	In  string `json:"in,omitempty"`
	Out string `json:"out,omitempty"`
	Net string `json:"net,omitempty"`
}

type Point struct {
	Date string `json:"date"`
	Amounts
}

type Summary struct {
	Currency string   `json:"currency"`
	Scale    int      `json:"scale"`
	Current  Amounts  `json:"current"`
	Previous Amounts  `json:"previous"`
	Today    Amounts  `json:"today"`
	Seven    Amounts  `json:"seven"`
	Thirty   Amounts  `json:"thirty"`
	Incoming *Stats   `json:"incoming,omitempty"`
	Outgoing *Stats   `json:"outgoing,omitempty"`
	Trend    []*Point `json:"trend"`
	points   map[string]*Point
}

type Group struct {
	Dimension
	Stats
}

type Dimension struct {
	Direction   string `json:"direction"`
	Currency    string `json:"currency"`
	Platform    string `json:"platform,omitempty"`
	Party       string `json:"party,omitempty"`
	PartyID     string `json:"partyId,omitempty"`
	Warehouse   string `json:"warehouse,omitempty"`
	WarehouseID string `json:"warehouseId,omitempty"`
}

type Stats struct {
	Count         int       `json:"count"`
	Unconfirmed   int       `json:"unconfirmed"`
	Blocked       int       `json:"blocked"`
	Review        int       `json:"review"`
	Missing       int       `json:"missing"`
	Settled       int       `json:"settled"`
	Partial       int       `json:"partial"`
	Unpaid        int       `json:"unpaid"`
	DueCount      int       `json:"dueCount"`
	LateCount     int       `json:"lateCount"`
	LateDays      int       `json:"lateDays"`
	Confirmed     string    `json:"confirmed"`
	Paid          string    `json:"paid"`
	Open          string    `json:"open"`
	Excess        string    `json:"excess"`
	DueAmount     string    `json:"dueAmount"`
	Overdue       string    `json:"overdue"`
	Today         string    `json:"today"`
	Seven         string    `json:"seven"`
	Thirty        string    `json:"thirty"`
	Period        string    `json:"period"`
	Prior         string    `json:"prior"`
	Aging         [7]string `json:"aging"`
	Early         int       `json:"early"`
	OnTime        int       `json:"onTime"`
	Late          int       `json:"late"`
	Samples       int       `json:"samples"`
	Days          int       `json:"days"`
	MaxDays       *int      `json:"maxDays"`
	Weight        string    `json:"weight"`
	WeightedDays  string    `json:"weightedDays"`
	ClosedSamples int       `json:"closedSamples"`
	ClosedDays    int       `json:"closedDays"`
	Excluded      int       `json:"excluded"`
}

// Detail can also describe a balance without a movement (e.g. unpaid orders).
type Detail struct {
	CreditSince string `json:"creditSince,omitempty"`
	Dimension
	ID         uuid.UUID `json:"id"`
	Number     string    `json:"number"`
	State      string    `json:"state"`
	First      string    `json:"first,omitempty"`
	Last       string    `json:"last,omitempty"`
	Due        string    `json:"due,omitempty"`
	Confirmed  string    `json:"confirmed,omitempty"`
	Open       string    `json:"open,omitempty"`
	Excess     string    `json:"excess,omitempty"`
	Adjusted   string    `json:"adjusted,omitempty"`
	EntryID    string    `json:"entryId,omitempty"`
	Reference  string    `json:"reference,omitempty"`
	Actor      string    `json:"actor,omitempty"`
	Amount     string    `json:"amount,omitempty"`
	OccurredOn string    `json:"occurredOn,omitempty"`
	CreatedAt  string    `json:"createdAt,omitempty"`
	Reversal   string    `json:"reversal,omitempty"`
	Cycle      *int      `json:"cycle,omitempty"`
	date       string
}
