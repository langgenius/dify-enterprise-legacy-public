package slice

import (
	"reflect"
	"testing"
)

func TestCopyStrings(t *testing.T) {
	var src1 []string
	dest1 := CopyStrings(src1)

	if !reflect.DeepEqual(src1, dest1) {
		t.Errorf("%v and %v are not equal", src1, dest1)
	}

	src2 := []string{}
	dest2 := CopyStrings(src2)

	if !reflect.DeepEqual(src2, dest2) {
		t.Errorf("%v and %v are not equal", src2, dest2)
	}

	src3 := []string{"a", "c", "b"}
	dest3 := CopyStrings(src3)

	if !reflect.DeepEqual(src3, dest3) {
		t.Errorf("%v and %v are not equal", src3, dest3)
	}

	src3[0] = "A"
	if reflect.DeepEqual(src3, dest3) {
		t.Errorf("CopyStrings didn't make a copy")
	}
}

func TestSortStrings(t *testing.T) {
	src := []string{"a", "c", "b"}
	dest := SortStrings(src)
	expected := []string{"a", "b", "c"}

	if !reflect.DeepEqual(dest, expected) {
		t.Errorf("SortString didn't sort the strings")
	}

	if !reflect.DeepEqual(src, expected) {
		t.Errorf("SortString didn't sort in place")
	}
}

func TestContainsString(t *testing.T) {
	src := []string{"aa", "bb", "cc"}
	if !ContainsString(src, "bb", nil) {
		t.Errorf("ContainsString didn't find the string as expected")
	}

	modifier := func(s string) string {
		if s == "cc" {
			return "ee"
		}
		return s
	}
	if !ContainsString(src, "ee", modifier) {
		t.Errorf("ContainsString didn't find the string by modifier")
	}

	src = make([]string, 0)
	if ContainsString(src, "", nil) {
		t.Errorf("The result returned is not the expected result")
	}
}

func TestRemoveString(t *testing.T) {
	modifier := func(s string) string {
		if s == "ab" {
			return "ee"
		}
		return s
	}
	tests := []struct {
		testName string
		input    []string
		remove   string
		modifier func(s string) string
		want     []string
	}{
		{
			testName: "Nil input slice",
			input:    nil,
			remove:   "",
			modifier: nil,
			want:     nil,
		},
		{
			testName: "Slice doesn't contain the string",
			input:    []string{"a", "ab", "cdef"},
			remove:   "NotPresentInSlice",
			modifier: nil,
			want:     []string{"a", "ab", "cdef"},
		},
		{
			testName: "All strings removed, result is nil",
			input:    []string{"a"},
			remove:   "a",
			modifier: nil,
			want:     nil,
		},
		{
			testName: "No modifier func, one string removed",
			input:    []string{"a", "ab", "cdef"},
			remove:   "ab",
			modifier: nil,
			want:     []string{"a", "cdef"},
		},
		{
			testName: "No modifier func, all(three) strings removed",
			input:    []string{"ab", "a", "ab", "cdef", "ab"},
			remove:   "ab",
			modifier: nil,
			want:     []string{"a", "cdef"},
		},
		{
			testName: "Removed both the string and the modifier func result",
			input:    []string{"a", "cd", "ab", "ee"},
			remove:   "ee",
			modifier: modifier,
			want:     []string{"a", "cd"},
		},
	}
	for _, tt := range tests {
		if got := RemoveString(tt.input, tt.remove, tt.modifier); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%v: RemoveString(%v, %q, %T) = %v WANT %v", tt.testName, tt.input, tt.remove, tt.modifier, got, tt.want)
		}
	}
}

func TestPaging(t *testing.T) {
	tests := []struct {
		name     string
		slice    []int
		page     int
		pageSize int
		expected []int
	}{
		{
			name:     "empty slice",
			slice:    []int{},
			page:     1,
			pageSize: 5,
			expected: []int{},
		},
		{
			name:     "nil slice",
			slice:    nil,
			page:     1,
			pageSize: 5,
			expected: nil,
		},
		{
			name:     "zero page defaults to 1",
			slice:    []int{1, 2, 3},
			page:     0,
			pageSize: 2,
			expected: []int{1, 2},
		},
		{
			name:     "negative page defaults to 1",
			slice:    []int{1, 2, 3},
			page:     -1,
			pageSize: 2,
			expected: []int{1, 2},
		},
		{
			name:     "zero page size defaults to 10",
			slice:    []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
			page:     1,
			pageSize: 0,
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		},
		{
			name:     "negative page size defaults to 10",
			slice:    []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
			page:     1,
			pageSize: -5,
			expected: []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10},
		},
		{
			name:     "page beyond available data",
			slice:    []int{1, 2, 3},
			page:     5,
			pageSize: 2,
			expected: []int{},
		},
		{
			name:     "page size larger than slice",
			slice:    []int{1, 2, 3},
			page:     1,
			pageSize: 10,
			expected: []int{1, 2, 3},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := Paging(tt.slice, tt.page, tt.pageSize)
			if !reflect.DeepEqual(result, tt.expected) {
				t.Errorf("Paging(%v, %d, %d) = %v, want %v", tt.slice, tt.page, tt.pageSize, result, tt.expected)
			}
		})
	}
}
