package plugin

import (
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/langgenius/dify-plugin-daemon/pkg/entities/plugin_entities"
	"k8s.io/apimachinery/pkg/api/resource"
)

const (
	CategoryExtension = string(plugin_entities.PLUGIN_CATEGORY_EXTENSION)
)

// Plugin denotes data in plugins table in plugin db.
type Plugin struct {
	PluginUniqueIdentifier string `json:"plugin_unique_identifier"`
}

type Installation struct {
	Id                     string `json:"id"`
	TenantId               string `json:"tenant_id"`
	Source                 string `json:"source"`
	PluginUniqueIdentifier string `json:"plugin_unique_identifier"`
}

type Declaration struct {
	Icon     string            `json:"icon"`
	IconDark string            `json:"icon_dark"`
	Category string            `json:"category"`
	Name     string            `json:"name"`
	Label    map[string]string `json:"label"`
}

type PluginAggregation struct {
	PluginUniqueIdentifier string          `json:"plugin_unique_identifier"`
	PluginID               string          `json:"plugin_id"`
	Type                   string          `json:"type"`
	Version                string          `json:"version"`
	Checksum               string          `json:"checksum"`
	Installations          []*Installation `json:"installations"`
	Declaration            *Declaration    `json:"declaration"`
	Source                 string          `json:"source"`
	InstallTasksInProgress []*InstallTask  `json:"install_tasks_in_progress"`
}

// PluginCategory is a category of plugins, each category contains a list of plugins
// of same pluginId and different versions
// for example, langgenius/wikipedia:1.0 and langgenius/wikipedia:2.0 are in the same category
type PluginType struct {
	PluginID string               `json:"plugin_id"`
	Plugins  []*PluginAggregation `json:"plugins"`
}

type InstallTaskPluginItem struct {
	PluginUniqueIdentifier string            `json:"plugin_unique_identifier"`
	Status                 string            `json:"status"`
	Icon                   string            `json:"icon"`
	IconDark               string            `json:"icon_dark"`
	Labels                 map[string]string `json:"labels"`
	Message                string            `json:"message"`
}

type InstallTask struct {
	ID        string                  `json:"id"`
	CreatedAt time.Time               `json:"created_at"`
	UpdatedAt time.Time               `json:"updated_at"`
	Status    string                  `json:"status"`
	Plugins   []InstallTaskPluginItem `json:"plugins"`
	TenantID  string                  `json:"tenant_id"`
}

type ConfigType string
type ConfigSet []*PluginInstanceConfig

const (
	ConfigTypeResource           ConfigType = "resource"
	ConfigTypeEnv                ConfigType = "env"
	globalPluginInstanceId                  = "__global__"
	globalPluginUniqueIdentifier            = "__global__"

	KeyCpuRequest    = "cpu_request"
	KeyCpuLimit      = "cpu_limit"
	KeyMemoryRequest = "memory_request"
	KeyMemoryLimit   = "memory_limit"
	ValueDeleted     = "enterprise.dify.ai/__deleted__"
	// this is used to notify all installed plugin instances that a global env is deleted
	// the plugin instance will delete the env on next restart
	ValueGloballyDeleted = "enterprise.dify.ai/__globally_deleted__"

	EnvNamePattern = "^[a-zA-Z_][a-zA-Z0-9_]*$"
)

func (c ConfigType) String() string {
	return string(c)
}

type PluginInstanceConfig struct {
	PluginInstanceID       string
	PluginUniqueIdentifier string
	Key                    string
	Value                  string
	ConfigType             string
	IsDirty                bool
	SavedValue             string
	CreatedAt              time.Time
}

func (c *PluginInstanceConfig) Delete() {
	if c.ConfigType == ConfigTypeEnv.String() {
		c.Value = ValueDeleted
	}
}

func (c *PluginInstanceConfig) SetValue(value string) {
	c.Value = value
	c.IsDirty = true
}

func (c *PluginInstanceConfig) Commit() {
	if c.IsDirty {
		c.SavedValue = c.Value
		c.IsDirty = false
	}
}

func (c *PluginInstanceConfig) Abort() {
	if c.Value == ValueGloballyDeleted {
		return
	}
	if c.IsDirty {
		c.Value = c.SavedValue
		c.IsDirty = false
	}
}

func (c *PluginInstanceConfig) IsDeleted() bool {
	return c.Value == ValueDeleted || c.Value == ValueGloballyDeleted
}

func (c *PluginInstanceConfig) RealValue() string {
	if c.IsDirty {
		return c.Value
	}
	return c.SavedValue
}

func (c *PluginInstanceConfig) Verify() error {
	// validate env, cpu, memory
	switch c.ConfigType {
	case ConfigTypeEnv.String():
		if _, err := regexp.MatchString(EnvNamePattern, c.Key); err != nil {
			return errors.New("env name is invalid")
		}
	case ConfigTypeResource.String():
		_, err := resource.ParseQuantity(c.Value)
		if err != nil {
			return errors.New("resource value is invalid")
		}
	}
	return nil
}

type PluginGlobalReference struct {
	PluginUniqueIdentifier string
	GlobalTenantId         string
}

var (
	ErrFilenameFormat = errors.New("Incorrect format")
	ErrSuffix         = errors.New("Suffix error, not a difypkg")
)

type PluginList struct {
	Num   int
	Items []*PluginPackageDescripter
}

type PluginPackageDescripter struct {
	Name                   string `json:"name"`
	Vendor                 string `json:"vendor"`
	Version                string `json:"version"`
	Checksum               string `json:"checksum"`
	ID                     string `json:"id"`
	PluginUniqueIdentifier string `json:"plugin_unique_identifier"`
}

func NewPluginPackageDescripter(checksum string, version string, name string, vendor string) *PluginPackageDescripter {
	id := md5.Sum([]byte(checksum))
	idString := hex.EncodeToString(id[:])
	return &PluginPackageDescripter{
		Checksum: checksum,
		Version:  version,
		Name:     name,
		Vendor:   vendor,
		ID:       idString,
	}
}

func ParseName(name string) (*PluginPackageDescripter, error) {
	suffix := ".difypkg"
	if !strings.HasSuffix(name, suffix) {
		return nil, ErrSuffix
	}
	filename := strings.TrimSuffix(name, suffix)
	hashStrings := strings.Split(filename, "@")
	if len(hashStrings) != 4 {
		return nil, ErrFilenameFormat
	}
	checkSum := hashStrings[3]
	return NewPluginPackageDescripter(checkSum, hashStrings[2], hashStrings[1], hashStrings[0]), nil
}

func (p *PluginPackageDescripter) DisplayName() string {
	return fmt.Sprintf("%s-%s_%s", p.Vendor, p.Name, p.Version)
}

func (p *PluginPackageDescripter) ImageName() string {
	return fmt.Sprintf("%s-%s", p.Name, p.ID)
}

func (p *PluginPackageDescripter) ImageTag() string {
	return p.Version
}

func (p *PluginPackageDescripter) ImageNameWithTag() string {
	return fmt.Sprintf("%s:%s", p.ImageName(), p.Version)
}
