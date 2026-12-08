// Package nest lays out the day's parts on bar stock (one dimension) and on
// sheets (two dimensions) so that as little material as possible ends up in
// the scrap bin, and says what each part costs in material.
//
// Lengths are whole millimetres and money is whole minor units (paise or
// centavos), so every figure the package reports adds up exactly. Nothing here
// touches the disk or the network.
package nest

import (
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
)

// Money is an amount in minor units: paise for rupees, centavos for pesos.
type Money int64

// maxMoney keeps every amount well inside int64 even after multiplying by a
// count of bars or sheets.
const maxMoney Money = 1e13 // 100 billion in major units

// ParseMoney reads an amount the way a person types it — "1250", "1,250.5",
// "₹ 1250.50" — into minor units without going through a binary float. More
// than two decimal places is refused rather than rounded, because a price with
// three decimals is a typing mistake more often than it is a price.
func ParseMoney(raw string) (Money, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "₹")
	s = strings.TrimPrefix(s, "₱")
	s = strings.TrimPrefix(s, "Rs.")
	s = strings.TrimPrefix(s, "PHP")
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", "")
	if s == "" {
		return 0, nil
	}
	if strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("%q: a price cannot be negative", raw)
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if hasDot && len(frac) > 2 {
		return 0, fmt.Errorf("%q: give at most two decimal places", raw)
	}
	if whole == "" {
		whole = "0"
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w < 0 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil || f < 0 {
		return 0, fmt.Errorf("%q is not an amount", raw)
	}
	if w > int64(maxMoney/100) {
		return 0, fmt.Errorf("%q is larger than this tool will price", raw)
	}
	return Money(w*100 + f), nil
}

// String formats minor units as a plain decimal, "1250.50".
func (m Money) String() string {
	sign := ""
	if m < 0 {
		sign, m = "-", -m
	}
	return fmt.Sprintf("%s%d.%02d", sign, int64(m)/100, int64(m)%100)
}

// MulDiv returns m × num ÷ den rounded half up, without overflowing on the way.
func MulDiv(m Money, num, den int64) Money {
	if den <= 0 {
		return 0
	}
	p := new(big.Int).Mul(big.NewInt(int64(m)), big.NewInt(num))
	p.Add(p, big.NewInt(den/2))
	p.Quo(p, big.NewInt(den))
	return Money(p.Int64())
}

// Allocate splits total across the weights in proportion, by largest
// remainder, so that the shares always add back to exactly total. A zero
// total weight gives nothing to anyone.
func Allocate(total Money, weights []int64) ([]Money, error) {
	out := make([]Money, len(weights))
	var sum int64
	for _, w := range weights {
		if w < 0 {
			return nil, errors.New("allocation weights cannot be negative")
		}
		sum += w
	}
	if total < 0 {
		return nil, errors.New("cannot allocate a negative amount")
	}
	if sum == 0 || total == 0 {
		return out, nil
	}
	type rem struct {
		i int
		r *big.Int
	}
	rems := make([]rem, len(weights))
	bigTotal := big.NewInt(int64(total))
	bigSum := big.NewInt(sum)
	var given Money
	for i, w := range weights {
		q, r := new(big.Int).QuoRem(new(big.Int).Mul(bigTotal, big.NewInt(w)), bigSum, new(big.Int))
		out[i] = Money(q.Int64())
		given += out[i]
		rems[i] = rem{i, r}
	}
	// Hand the leftover minor units to the largest remainders, earliest first
	// on a tie, so the result does not depend on map order or luck.
	left := total - given
	for left > 0 {
		best := -1
		for j := range rems {
			if rems[j].r.Sign() < 0 {
				continue
			}
			if best < 0 || rems[j].r.Cmp(rems[best].r) > 0 {
				best = j
			}
		}
		out[rems[best].i]++
		rems[best].r.SetInt64(-1)
		left--
	}
	return out, nil
}
