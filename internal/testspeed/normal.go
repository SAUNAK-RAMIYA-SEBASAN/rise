//go:build !race

// Package testspeed holds what time limits in tests are multiplied by. The race
// detector makes code 5 to 20 times slower, so limits meant for normal runs fail
// there without anything being wrong.
package testspeed

// Slower is the factor for the current build.
const Slower = 1
