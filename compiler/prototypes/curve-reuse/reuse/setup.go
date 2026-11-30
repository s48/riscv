package reuse

// The package's one init function, so that the order is explicit: Go
// runs a package's init functions in the order of their files' names,
// and Ed25519 needs p25519Ctx, which setupX25519 makes.
func init() {
	setupX25519()
	setupEd25519()
	setupEcdsa()
}
