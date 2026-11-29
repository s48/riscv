// Copyright 2026 Richard Kelsey. All rights reserved.
// See file LICENSE for notices and license.

package vartests

// The init functions run after the package variables are initialized,
// in the order of their files' names and then in source order, so this
// one, in a_init.go, runs first.  pvLater is initialized by code.
func init() {
	pvInitOrder = pvLater / 8
}
