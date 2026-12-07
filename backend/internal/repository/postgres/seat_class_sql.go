package postgres

import "fmt"

// seatClassPredicate only receives SQL aliases and placeholders chosen by the
// repository code. User input is always a bound value, never interpolated.
func seatClassPredicate(seatAlias, vehicleAlias, placeholder string) string {
	class := fmt.Sprintf("upper(%s.deck_or_class)", seatAlias)
	typeName := fmt.Sprintf("upper(%s.type::text)", vehicleAlias)
	return fmt.Sprintf(`(
		%s = '' OR
		(%s = 'BUS' AND ((%s = 'AC' AND (%s = 'AC' OR %s LIKE 'AC_%%')) OR (%s = 'NON_AC' AND (%s LIKE 'NON_AC_%%' OR %s LIKE 'NON-AC_%%')))) OR
		(%s = 'TRAIN' AND ((%s = 'AC' AND (%s = 'SNIGDHA' OR %s LIKE 'AC_%%')) OR (%s = 'SHOVON' AND (%s IN ('SHOVON','SHOVON_CHAIR'))) OR (%s = 'CABIN' AND %s LIKE '%%CABIN%%'))) OR
		(%s = 'LAUNCH' AND ((%s = 'STANDARD' AND (%s IN ('DECK','STANDARD','DECK_CHAIR'))) OR (%s = 'CABIN' AND %s LIKE '%%CABIN%%' AND %s NOT LIKE 'AC_CABIN%%' AND %s NOT LIKE 'CABIN_AC%%') OR (%s = 'AC_CABIN' AND (%s LIKE 'AC_CABIN%%' OR %s LIKE 'CABIN_AC%%'))))
	)`,
		placeholder,
		typeName, placeholder, class, class, placeholder, class, class,
		typeName, placeholder, class, class, placeholder, class, placeholder, class,
		typeName, placeholder, class, placeholder, class, class, class, placeholder, class, class)
}
