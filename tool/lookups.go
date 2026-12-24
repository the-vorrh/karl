package tool

// leftOut says how many matches were left out for being calls that only
// looked into history. These are all the words an answer has for it.
func leftOut(n int) []string {
	if n == 0 {
		return nil
	}
	return []string{plural(n, "lookup", "lookups") + " left out"}
}
