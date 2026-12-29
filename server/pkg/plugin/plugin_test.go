package plugin

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type PluginCase struct {
	PluginFilename string
	Plugin         PluginPackageDescripter
	Error          error
}

var pluginTestCases = []PluginCase{
	{
		PluginFilename: "langgenius-badapple_0.0.1@98b882c1faa466ee628cbd0400f911dcbaed926a143b4a99d0e06fff73326da5.difypkg",
		Plugin:         PluginPackageDescripter{},
		Error:          ErrFilenameFormat,
	},
	{
		PluginFilename: "langgenius-badapple_0.0.1@98b882c1faa466ee628cbd0400f911dcbaed926a143b4a99d0e06fff73326da5",
		Plugin:         PluginPackageDescripter{},
		Error:          ErrSuffix,
	},
	{
		PluginFilename: "langgenius_bad@apple_0.0.1@98b882c1faa466ee628cbd0400f911dcbaed926a143b4a99d0e06fff73326da5.difypkg",
		Plugin:         PluginPackageDescripter{},
		Error:          ErrFilenameFormat,
	},
	{
		PluginFilename: "langgenius@oaicompat_dify_model@0.0.1@0ab77f0adfcc16871eec90984797583808ecee66a87cc0005c85139c1333ad34.difypkg",
		Plugin: PluginPackageDescripter{
			Checksum: "0ab77f0adfcc16871eec90984797583808ecee66a87cc0005c85139c1333ad34",
			ID:       "0636944c7d0f81b24ffc81e634899410",
			Name:     "oaicompat_dify_model",
			Version:  "0.0.1",
			Vendor:   "langgenius",
		},
		Error: nil,
	}, {
		PluginFilename: "yixiao0@fabricatedspeech@0.0.1@ee1e850082bf5bba51a3b0c5971e25f1231cbcdd1d1f7fe0a47945e1d87829e9.difypkg",
		Plugin: PluginPackageDescripter{
			Checksum: "ee1e850082bf5bba51a3b0c5971e25f1231cbcdd1d1f7fe0a47945e1d87829e9",
			ID:       "17db7b579d5dc5bb57ba30b8063376aa",
			Name:     "fabricatedspeech",
			Version:  "0.0.1",
			Vendor:   "yixiao0",
		},
		Error: nil,
	},
}

func TestParseName(t *testing.T) {
	for _, tc := range pluginTestCases {
		t.Run(tc.PluginFilename, func(t *testing.T) {
			pluginConfig, err := ParseName(tc.PluginFilename)
			if tc.Error != nil {
				assert.ErrorIs(t, err, tc.Error)
				return
			}

			assert.NoError(t, err)
			assert.Equal(t, tc.Plugin.Name, pluginConfig.Name)
			assert.Equal(t, tc.Plugin.Version, pluginConfig.Version)
			assert.Equal(t, tc.Plugin.Checksum, pluginConfig.Checksum)
			assert.Equal(t, tc.Plugin.ID, pluginConfig.ID)
			assert.Equal(t, tc.Plugin.Vendor, pluginConfig.Vendor)
		})
	}
}
