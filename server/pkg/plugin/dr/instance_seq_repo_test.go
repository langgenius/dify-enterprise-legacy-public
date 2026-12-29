package dr

import "testing"

func TestFormatInstanceName(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		pluginID string
		seq      int64
		want     string
	}{
		{
			name:     "seq_1_uses_plain_plugin_id",
			pluginID: "plugin-abc",
			seq:      1,
			want:     "plugin-abc",
		},
		{
			name:     "seq_2_uses_double_dash_suffix",
			pluginID: "plugin-abc",
			seq:      2,
			want:     "plugin-abc--2",
		},
		{
			name:     "seq_10_uses_double_dash_suffix",
			pluginID: "plugin-abc",
			seq:      10,
			want:     "plugin-abc--10",
		},
		{
			name:     "seq_0_falls_back_to_plain_plugin_id",
			pluginID: "plugin-abc",
			seq:      0,
			want:     "plugin-abc",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := formatInstanceName(tc.pluginID, tc.seq)
			if got != tc.want {
				t.Fatalf("formatInstanceName(%q, %d) = %q, want %q", tc.pluginID, tc.seq, got, tc.want)
			}
		})
	}
}
