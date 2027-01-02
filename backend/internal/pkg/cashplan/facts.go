package cashplan

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Omitted dates remain unknown, including on v1 idempotent retries. A supplied
// date is part of the serialized command and must agree with its registration.
func ValidOccurrence(value string, movement bool, registered time.Time) bool {
	if value == "" {
		return true
	}
	d, err := time.Parse(time.DateOnly, value)
	return movement && err == nil && d.Year() >= 1900 && !d.After(registered.UTC())
}

func CurrencyExponent(currency string) int {
	switch strings.ToUpper(currency) {
	case "BIF", "CLP", "DJF", "GNF", "JPY", "KMF", "KRW", "MGA", "PYG", "RWF", "UGX", "VND", "VUV", "XAF", "XOF", "XPF":
		return 0
	case "BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND":
		return 3
	case "CLF", "UYW":
		return 4
	default:
		return 2
	}
}

var ErrLimit = errors.New("cash evidence scope too large")

// Filter and Document are in-process projections, not ledger models or HTTP payloads.
// Amounts remain in source units until the reporting boundary.
type Filter struct {
	Tenant                    int64
	AsOf                      time.Time
	Stores                    []uuid.UUID // nil = full access, empty = no access
	Platform, Currency        string
	Shop, Supplier, Warehouse uuid.UUID
	Suppliers, Warehouses     bool
}

type Document struct {
	ID                                               uuid.UUID
	Number, Direction, Currency, State, Version      string
	Platform, Party, PartyID, Warehouse, WarehouseID string
	First, Last, Due, CreditSince                    string
	Confirmed, Paid, Open, Excess, Opening, Adjusted int64
	Movements                                        []Movement
}

// MaxMovements bounds the cash-flow report, including reversed movements.
const MaxMovements = 100000

type Movement struct {
	ID, Actor             uuid.UUID
	Amount                int64
	Reference, OccurredOn string
	CreatedAt             time.Time
	Reversal              string
}
