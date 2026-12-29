package ptr

//go:fix inline
func StringPtr(s string) *string {
	return new(s)
}

//go:fix inline
func IntPtr(i int) *int {
	return new(i)
}

//go:fix inline
func BoolPtr(b bool) *bool {
	return new(b)
}

//go:fix inline
func ToPtr[T any](v T) *T {
	return new(v)
}

// Deref returns the pointee, or the zero value of T when p is nil.
func Deref[T any](p *T) T {
	if p == nil {
		var zero T
		return zero
	}
	return *p
}

// Clone returns a copy of the pointee, so a caller can hand out a nillable field
// without sharing the pointer it was decoded into.
func Clone[T any](v *T) *T {
	if v == nil {
		return nil
	}
	return new(*v)
}
