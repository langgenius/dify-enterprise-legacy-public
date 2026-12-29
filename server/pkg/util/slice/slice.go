package slice

import "slices"

import "sort"

func Contains[T comparable](source []T, target T) bool {
	return slices.Contains(source, target)
}

func Filter[T any](s []T, f func(T) bool) []T {
	var r []T
	for _, v := range s {
		if f(v) {
			r = append(r, v)
		}
	}
	return r
}

func HasIntersection[T comparable](lst1, lst2 []T) bool {
	if len(lst1) > len(lst2) {
		lst1, lst2 = lst2, lst1
	}
	set := make(map[T]struct{}, len(lst1))
	for _, item := range lst1 {
		set[item] = struct{}{}
	}
	for _, item := range lst2 {
		if _, ok := set[item]; ok {
			return true
		}
	}
	return false
}

func Find[T any](s []T, f func(T) bool) (T, bool) {
	var result T
	for _, v := range s {
		if f(v) {
			return v, true
		}
	}

	return result, false
}

func Map[T any, R any](s []T, f func(T) R) []R {
	var r []R
	for _, v := range s {
		r = append(r, f(v))
	}
	return r
}

func Intersect[T comparable](s1, s2 []T) []T {
	result := make([]T, 0)
	set := make(map[T]struct{}, len(s1))
	for _, item := range s1 {
		set[item] = struct{}{}
	}
	for _, item := range s2 {
		if _, ok := set[item]; ok {
			result = append(result, item)
		}
	}
	return result
}

func CopyStrings(s []string) []string {
	if s == nil {
		return nil
	}
	c := make([]string, len(s))
	copy(c, s)
	return c
}

func SortStrings(s []string) []string {
	sort.Strings(s)
	return s
}

// ContainsString checks if a given slice of strings contains the provided string.
// If a modifier func is provided, it is called with the slice item before the comparation.
func ContainsString(slice []string, s string, modifier func(s string) string) bool {
	for _, item := range slice {
		if item == s {
			return true
		}
		if modifier != nil && modifier(item) == s {
			return true
		}
	}
	return false
}

// RemoveString returns a newly created []string that contains all items from slice that
// are not equal to s and modifier(s) in case modifier func is provided.
func RemoveString(slice []string, s string, modifier func(s string) string) []string {
	newSlice := make([]string, 0)
	for _, item := range slice {
		if item == s {
			continue
		}
		if modifier != nil && modifier(item) == s {
			continue
		}
		newSlice = append(newSlice, item)
	}
	if len(newSlice) == 0 {
		// Sanitize for unit tests so we don't need to distinguish empty array
		// and nil.
		newSlice = nil
	}
	return newSlice
}

// Paging returns a new slice of T that contains the items from the original slice
// page starts from 1
func Paging[T any](s []T, page, pageSize int) []T {
	if page <= 0 {
		page = 1
	}
	if pageSize <= 0 {
		pageSize = 10
	}
	start := min((page-1)*pageSize, len(s))
	end := min(start+pageSize, len(s))
	return s[start:end]
}

func Keys[T comparable, V any](m map[T]V) []T {
	keys := make([]T, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	return keys
}

func Values[T any](m map[string]T) []T {
	values := make([]T, 0, len(m))
	for _, v := range m {
		values = append(values, v)
	}
	return values
}
