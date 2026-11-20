package route

// Fixed marks a handler argument that contributes a fixed path segment
// when bound by a FixedNamedPath provider. For example, arguments
// probeAPI, v1 Fixed contribute /probe-api/v1.
type Fixed struct{}
