package plugin

import "testing"

// These values form a public compatibility contract: customers building plugin
// images externally derive image names with this exact formula. Do not change
// the expected strings without a coordinated announcement (docs/plugin-external-build).
func TestImageNamingContract(t *testing.T) {
	plg, err := ParseName("langgenius@aws@0.0.1@dummychecksumvalue.difypkg")
	if err != nil {
		t.Fatalf("ParseName: %v", err)
	}
	// md5("dummychecksumvalue") = fa523ef3d7d9916396ec5630f3b78dcc
	if got, want := plg.ID, "fa523ef3d7d9916396ec5630f3b78dcc"; got != want {
		t.Errorf("ID = %q, want %q", got, want)
	}
	if got, want := plg.ImageName(), "aws-fa523ef3d7d9916396ec5630f3b78dcc"; got != want {
		t.Errorf("ImageName = %q, want %q", got, want)
	}
	if got, want := plg.ImageTag(), "0.0.1"; got != want {
		t.Errorf("ImageTag = %q, want %q", got, want)
	}
	if got, want := plg.ImageNameWithTag(), "aws-fa523ef3d7d9916396ec5630f3b78dcc:0.0.1"; got != want {
		t.Errorf("ImageNameWithTag = %q, want %q", got, want)
	}
	if plg.Vendor != "langgenius" || plg.Checksum != "dummychecksumvalue" {
		t.Errorf("vendor/checksum parse broken: %+v", plg)
	}
}
