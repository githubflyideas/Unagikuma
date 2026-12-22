package store

// checkPassword is CheckPasswordErr for tests that only need the answer.
func checkPassword(hash, pw string) bool {
	ok, _ := CheckPasswordErr(hash, pw, TierGeneral)
	return ok
}
