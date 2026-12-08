package fleet

import (
	"fmt"
	"strconv"
	"strings"
)

// Currency follows the vehicle's market. Amounts are always held as int64
// minor units — paise or centavos — so no binary float ever touches money.
type Currency string

const (
	INR Currency = "INR"
	PHP Currency = "PHP"
)

// Symbol is the sign printed before an amount.
func (c Currency) Symbol() string {
	if c == PHP {
		return "₱"
	}
	return "₹"
}

// maxMinor keeps any single amount far below int64 overflow even after
// summing a whole fleet's history.
const maxMinor = 1_000_000_000_000 // 10,000,000,000.00 in major units

// ParseMoney reads "1250", "1,250.5" or "1250.50" into minor units. Negative
// amounts and more than two decimals are refused rather than rounded.
func ParseMoney(s string) (int64, error) {
	s = strings.TrimSpace(strings.NewReplacer(",", "", "₹", "", "₱", "", " ", "").Replace(s))
	if s == "" {
		return 0, nil
	}
	whole, frac, hasDot := strings.Cut(s, ".")
	if whole == "" {
		whole = "0"
	}
	if hasDot && (frac == "" || len(frac) > 2) {
		return 0, fmt.Errorf("amount %q: use at most two decimal places", s)
	}
	for _, part := range []string{whole, frac} {
		for _, r := range part {
			if r < '0' || r > '9' {
				return 0, fmt.Errorf("amount %q is not a plain non-negative number", s)
			}
		}
	}
	if len(whole) > 12 {
		return 0, fmt.Errorf("amount %q is too large", s)
	}
	for len(frac) < 2 {
		frac += "0"
	}
	w, _ := strconv.ParseInt(whole, 10, 64)
	f, _ := strconv.ParseInt(frac, 10, 64)
	v := w*100 + f
	if v > maxMinor {
		return 0, fmt.Errorf("amount %q is too large", s)
	}
	return v, nil
}

// FormatMoney prints minor units with the currency sign. Rupees use Indian
// digit grouping (1,23,456.00); pesos use groups of three (123,456.00).
func FormatMoney(minor int64, c Currency) string {
	sign := ""
	if minor < 0 {
		sign = "-"
		minor = -minor
	}
	whole := strconv.FormatInt(minor/100, 10)
	return fmt.Sprintf("%s%s%s.%02d", sign, c.Symbol(), group(whole, c == INR), minor%100)
}

func group(digits string, indian bool) string {
	if len(digits) <= 3 {
		return digits
	}
	head, tail := digits[:len(digits)-3], digits[len(digits)-3:]
	step := 3
	if indian {
		step = 2
	}
	var parts []string
	for len(head) > step {
		parts = append([]string{head[len(head)-step:]}, parts...)
		head = head[:len(head)-step]
	}
	parts = append([]string{head}, parts...)
	return strings.Join(parts, ",") + "," + tail
}
