package access

import "slices"

type memberSet[T ~string] []T

func (ms memberSet[T]) valid(v T) bool {
	return slices.Contains(ms, v)
}

func (ms memberSet[T]) strings() []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = string(m)
	}
	return out
}
