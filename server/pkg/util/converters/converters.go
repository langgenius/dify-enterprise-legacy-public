package converters

// ConverterFunc is a marker type to organize converters.
type ConverterFunc[S, T any] func(S) T
type BiConverterFunc[S1, S2, T any] func(S1, S2) T
