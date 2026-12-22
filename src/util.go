package main

import "strings"

// okName: a name made of letters, digits and . _ - only (safe as a file name).
func okName(s string) bool {
	return s != "" && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789._-") == ""
}

// splitLine splits a "a|b|c" list line.
func splitLine(l string) []string { return strings.Split(l, "|") }
