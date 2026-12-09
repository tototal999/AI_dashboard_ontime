//go:build !windows

package main

// fromANSI returns b as text; outside Windows there is no ANSI code page.
func fromANSI(b []byte) string { return string(b) }
