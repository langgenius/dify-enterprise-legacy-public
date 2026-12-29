package pagination

import "testing"

func TestCalcOffset(t *testing.T) {
	tests := []struct {
		name          string
		pageNumber    int32
		resultPerPage int32
		want          int
	}{
		{"first page", 1, 10, 0},
		{"second page", 2, 10, 10},
		{"third page", 3, 20, 40},
		{"zero page", 0, 10, 0},
		{"negative page", -1, 10, 0},
		{"zero per page", 1, 0, 0},
		{"negative per page", 1, -1, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CalcOffset(tt.pageNumber, tt.resultPerPage); got != tt.want {
				t.Errorf("CalcOffset(%d, %d) = %d, want %d", tt.pageNumber, tt.resultPerPage, got, tt.want)
			}
		})
	}
}

func TestCalcOffset_NoOverflow(t *testing.T) {
	got := CalcOffset(2147483647, 2147483647)
	if got < 0 {
		t.Errorf("CalcOffset overflowed: got %d, want non-negative", got)
	}
}

func TestNormalizePageOption(t *testing.T) {
	t.Run("defaults", func(t *testing.T) {
		opt := NormalizePageOption(PageOption{}, 10)
		if opt.PageNumber != 1 || opt.ResultPerPage != 10 {
			t.Errorf("got page=%d perPage=%d, want 1/10", opt.PageNumber, opt.ResultPerPage)
		}
	})

	t.Run("caps page number", func(t *testing.T) {
		opt := NormalizePageOption(PageOption{PageNumber: 999999999}, 10)
		if opt.PageNumber != MaxPageNumber {
			t.Errorf("got page=%d, want %d", opt.PageNumber, MaxPageNumber)
		}
	})

	t.Run("caps result per page", func(t *testing.T) {
		opt := NormalizePageOption(PageOption{ResultPerPage: 999999999}, 10)
		if opt.ResultPerPage != MaxResultPerPage {
			t.Errorf("got perPage=%d, want %d", opt.ResultPerPage, MaxResultPerPage)
		}
	})

	t.Run("preserves valid values", func(t *testing.T) {
		opt := NormalizePageOption(PageOption{PageNumber: 5, ResultPerPage: 20}, 10)
		if opt.PageNumber != 5 || opt.ResultPerPage != 20 {
			t.Errorf("got page=%d perPage=%d, want 5/20", opt.PageNumber, opt.ResultPerPage)
		}
	})
}
