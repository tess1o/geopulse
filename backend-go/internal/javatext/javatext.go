// Package javatext writes values as the Java backend does, where a text must be the same: in exported files, and in hashes that are stored.
package javatext

import (
	"math"
	"strconv"
	"strings"
	"time"
)

// Decimal is like 5.0 or 1.0E-5.
func Decimal(v float64) string {
	const least, most = 1e-3, 1e7
	if a := math.Abs(v); v == 0 || a >= least && a < most {
		text := strconv.FormatFloat(v, 'f', -1, 64)
		if !strings.Contains(text, ".") {
			text += ".0"
		}
		return text
	}
	digits, exponent, _ := strings.Cut(strconv.FormatFloat(v, 'e', -1, 64), "e")
	if !strings.Contains(digits, ".") {
		digits += ".0"
	}
	n, _ := strconv.Atoi(exponent)
	return digits + "E" + strconv.Itoa(n)
}

// Instant writes no, three or six digits of the seconds.
func Instant(t time.Time) string {
	layout := "2006-01-02T15:04:05Z"
	switch micros := t.Nanosecond() / 1000; {
	case micros%1000 != 0:
		layout = "2006-01-02T15:04:05.000000Z"
	case micros != 0:
		layout = "2006-01-02T15:04:05.000Z"
	}
	return t.UTC().Format(layout)
}
