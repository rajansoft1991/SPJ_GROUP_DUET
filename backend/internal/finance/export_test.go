package finance

// SetDayBookOrderLimit lowers the Day Book's limit on documents that post nothing for a test, and
// returns what puts it back.
func SetDayBookOrderLimit(n int) (restore func()) {
	old := dayBookOrderLimit
	dayBookOrderLimit = n
	return func() { dayBookOrderLimit = old }
}
