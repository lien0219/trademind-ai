package cashplan

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCashPlanUTCWindows(t *testing.T) {
	asOf := time.Date(2026, 12, 25, 23, 0, 0, 0, time.FixedZone("MST", -7*3600))
	p := Plan{}
	for i, due := range []string{"2026-12-25", "2026-12-26", "2026-12-27", "2027-01-02", "2027-01-03", "2027-01-25", "2027-01-26"} {
		p.Add(asOf, "CNY", due, 1<<i)
	}
	p.Add(asOf, "JPY", "2026-12-26", math.MaxInt64)
	p.Add(asOf, "JPY", "2026-12-26", 1)
	p.Add(asOf, "USD", "2026-12-26", -5)
	require.Equal(t, Plan{
		"CNY": {Overdue: "1", Today: "2", NextSeven: "12", NextThirty: "60"},
		"JPY": {Overdue: "0", Today: "9223372036854775808", NextSeven: "0", NextThirty: "0"},
	}, p)
}
