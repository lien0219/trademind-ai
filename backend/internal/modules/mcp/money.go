package mcp

import (
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/trademind-ai/trademind/backend/internal/pkg/cashplan"
)

const moneyGuide = "Use the money map on each record. amount is a decimal string, amountMinor an integer string at the stated scale. Order totalAmount and SKU price are major; procurement uses hundredths; profit fees and refunds use ledger minor units; cash flow uses the returned scale. Missing/null/precision gaps are not zero. Do not aggregate different currencies or mix estimated and verified profit."

var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)
var amountPattern = regexp.MustCompile(`^-?[0-9]{1,80}(\.[0-9]{1,16})?$`)

// Convert the original JSON decimal text without a binary float round-trip.
// Precision loss is a data gap; never silently round to the nearest minor unit.
func moneyValue(value any, currency string, scale int, major bool) object {
	m := object{"currency": currency, "scale": scale, "amount": nil, "amountMinor": nil}
	if value == nil {
		m["gap"] = "missing"
		return m
	}
	var raw string
	switch v := value.(type) {
	case json.Number:
		raw = v.String()
	case string:
		raw = v
	case int64:
		raw = strconv.FormatInt(v, 10)
	}
	if !currencyCode.MatchString(currency) || scale < 0 || scale > 4 || !amountPattern.MatchString(raw) {
		m["gap"] = "invalid_currency_or_amount"
		return m
	}
	factor := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil)
	r, ok := new(big.Rat).SetString(raw)
	if !ok {
		m["gap"] = "invalid_amount"
		return m
	}
	if major {
		r.Mul(r, new(big.Rat).SetInt(factor))
	}
	if !r.IsInt() {
		m["gap"] = "precision"
		if major {
			m["amount"] = raw
		}
		return m
	}
	m["amountMinor"] = r.Num().String()
	m["amount"] = r.Quo(r, new(big.Rat).SetInt(factor)).FloatString(scale)
	return m
}

func annotateMoney(row object, currency string, scale int, path string) {
	if c, ok := row["currency"].(string); ok {
		currency = strings.ToUpper(c)
		scale = cashplan.CurrencyExponent(currency)
	}
	if n, ok := row["scale"].(json.Number); ok {
		v, err := strconv.Atoi(n.String())
		if err != nil {
			v = -1
		}
		scale = v
	}
	money := object{}
	for key, value := range row {
		switch v := value.(type) {
		case []object:
			for _, child := range v {
				annotateMoney(child, currency, scale, key)
			}
			continue
		case object:
			annotateMoney(v, currency, scale, key)
			continue
		}
		digits := scale
		major := false
		switch key {
		case "totalAmount", "price":
			major = true
		case "totalAmountMinor", "totalCostMinor", "lineAmountMinor", "unitCostMinor":
			digits = 2
		case "productCost", "freight", "refund", "platformFee", "advertisingFee", "warehouseFee":
			if path != "fees" {
				continue
			}
		case "in", "out", "net", "confirmed", "paid", "open", "overdue", "dueAmount":
			if path != "current" && path != "previous" && path != "incoming" && path != "outgoing" {
				continue
			}
		default:
			if !strings.HasSuffix(key, "Minor") {
				continue
			}
		}
		money[key] = moneyValue(value, currency, digits, major)
	}
	if len(money) > 0 {
		row["money"] = money
	}
}
