package route

import "strconv"

// ProvideFixed supplies a marker for a fixed path segment.
//
// Path: {argname}
func ProvideFixed() Fixed { return Fixed{} }

// Fixed marks an argument that contributes its name as a fixed path segment.
// For example, arguments probeAPI, v1 Fixed contribute /probe-api/v1.
// Add Bindings("github.com/generikvault/route") to use [ProvideFixed].
type Fixed struct{}

// String supplies a decoded path segment.
//
// Path: {argname}/{value}
func String(value string) string { return value }

// Int parses a decimal integer from a path segment.
//
// Path: {argname}/{value}
func Int(value string) (int, error) { return strconv.Atoi(value) }

// Bool parses a boolean from a path segment using strconv.ParseBool.
//
// Path: {argname}/{value}
func Bool(value string) (bool, error) { return strconv.ParseBool(value) }

// Float64 parses a floating-point number from a path segment.
//
// Path: {argname}/{value}
func Float64(value string) (float64, error) { return strconv.ParseFloat(value, 64) }
