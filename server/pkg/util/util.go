package util

import "maps"

func MergeMaps(m1, m2 map[string]string) map[string]string {
	if m1 == nil && m2 == nil {
		return nil
	}

	if m1 == nil {
		return m2
	}

	if m2 == nil {
		return m1
	}

	result := make(map[string]string, len(m1)+len(m2))

	maps.Copy(result, m1)

	maps.Copy(result, m2)

	return result
}

func IfElse[T any](condition bool, trueValue, falseValue T) T {
	if condition {
		return trueValue
	}
	return falseValue
}
