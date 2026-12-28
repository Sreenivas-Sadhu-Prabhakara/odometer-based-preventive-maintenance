package fleet

import (
	"errors"
	"fmt"
)

// Rule 62(1), Central Motor Vehicles Rules 1989: how long a certificate of
// fitness lasts when a transport vehicle's certificate is renewed. This is the
// only place these figures are kept.
//
//   - Clause (b): two years up to eight years old, one year when older.
//     G.S.R. 663(E), 12 September 2023, restating G.S.R. 272(E), 5 April 2022.
//     https://egazette.gov.in/WriteReadData/2023/248660.pdf
//     Unchanged by G.S.R. 349(E), 8 May 2026.
//     https://egazette.gov.in/WriteReadData/2026/272469.pdf
//   - Clause (ba), e-rickshaws and e-carts: three years. Read in one older
//     consolidated copy only. https://indiankanoon.org/doc/21520809/
const (
	fitnessRuleFrom        = Date("2022-04-05") // sources disagree on what applied before this day
	fitnessAgeLimitMonths  = 8 * 12
	fitnessYoungMonths     = 24
	fitnessOldMonths       = 12
	fitnessERickshawMonths = 36
)

// FitnessMonths is the validity rule 62 gives a transport vehicle's certificate
// renewed on issued. Zero months means the rule cannot be applied; why then
// says what is missing. The vehicle's age is counted to the renewal date.
// transport is false for a non-transport or a Philippine vehicle: clause (b)
// does not cover it (G.S.R. 349(E) gave non-transport vehicles clauses (e), (f)).
func FitnessMonths(registered, issued Date, transport, eRickshaw bool) (months int, why string, err error) {
	switch {
	case !registered.IsZero() && issued < registered:
		return 0, "", errors.New("the renewal date is before the vehicle was first registered")
	case !transport:
		return 0, "No suggestion: rule 62(1)(b) is for Indian transport vehicles. Tick \"Indian transport vehicle\" if this is one, or type the date printed on the certificate.", nil
	case issued < fitnessRuleFrom:
		return 0, fmt.Sprintf("No suggestion: a certificate issued before %s has run out by now. Type the date printed on the current one.", fitnessRuleFrom), nil
	case issued == registered:
		return fitnessYoungMonths, "2 years, for a new transport vehicle (rule 62(1)(a))", nil
	case eRickshaw:
		return fitnessERickshawMonths, "3 years, for an e-rickshaw or e-cart renewal (rule 62(1)(ba), read in one older copy of the rule: check it)", nil
	case registered.IsZero():
		return 0, "No suggestion: the period depends on the vehicle's age. Enter the date of first registration, or type the date printed on the certificate.", nil
	case issued <= registered.AddMonths(fitnessAgeLimitMonths):
		return fitnessYoungMonths, "2 years, because the vehicle is up to 8 years old (rule 62(1)(b))", nil
	}
	return fitnessOldMonths, "1 year, because the vehicle is more than 8 years old (rule 62(1)(b))", nil
}
