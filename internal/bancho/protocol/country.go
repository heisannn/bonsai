package protocol

import "strings"

// osuCountries lists ISO 3166-1 alpha-2 codes in the osu! client's numeric
// order (the index is the code sent in USER_PRESENCE), as in bancho.py.
var osuCountries = strings.Fields(`
oo AP EU AD AE AF AG AI AL AM AN AO AQ AR AS AT AU AW AZ BA BB BD BE BF BG BH
BI BJ BM BN BO BR BS BT BV BW BY BZ CA CC CD CF CG CH CI CK CL CM CN CO CR CU
CV CX CY CZ DE DJ DK DM DO DZ EC EE EG EH ER ES ET FI FJ FK FM FO FR FX GA GB
GD GE GF GH GI GL GM GN GP GQ GR GS GT GU GW GY HK HM HN HR HT HU ID IE IL IN
IO IQ IR IS IT JM JO JP KE KG KH KI KM KN KP KR KW KY KZ LA LB LC LI LK LR LS
LT LU LV LY MA MC MD MG MH MK ML MM MN MO MP MQ MR MS MT MU MV MW MX MY MZ NA
NC NE NF NG NI NL NO NP NR NU NZ OM PA PE PF PG PH PK PL PM PN PR PS PT PW PY
QA RE RO RU RW SA SB SC SD SE SG SH SI SJ SK SL SM SN SO SR ST SV SY SZ TC TD
TF TG TH TJ TK TM TN TO TL TR TT TV TW TZ UA UG UM US UY UZ VA VC VE VG VI VN
VU WF WS YE YT RS ZA ZM ME ZW XX A2 O1 AX GG IM JE BL MF`)

var countryIndex = func() map[string]uint8 {
	m := make(map[string]uint8, len(osuCountries))
	for i, c := range osuCountries {
		m[strings.ToUpper(c)] = uint8(i)
	}
	return m
}()

// CountryCode returns the osu! numeric code for an ISO-2 country code, or 0
// when it is unknown.
func CountryCode(iso2 string) uint8 {
	return countryIndex[strings.ToUpper(strings.TrimSpace(iso2))]
}

// KnownCountry reports whether iso2 has an osu! country code.
func KnownCountry(iso2 string) bool {
	_, ok := countryIndex[strings.ToUpper(strings.TrimSpace(iso2))]
	return ok
}
