package license

import (
	"bytes"
	b64 "encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
)

var (
	ErrOfflineCodeFormat          = errors.New("offline code format can't parse")
	ErrAppRunnerEnvCPULimitAbsent = errors.New("app-runner environment CPU limit is absent")
)

const (
	LICENSE_PRODUCT_UNLIMITED   = "DIFY_ENTERPRISE"
	LICENSE_PRODUCT_STANDARD    = "DIFY_ENTERPRISE_STANDARD"
	LICENSE_PRODUCT_SEAT        = "DIFY_ENTERPRISE_SEAT"
	defaultAppRunnerEnvCPUCores = 24
)

type License struct {
	UUID      uuid.UUID    `json:"uuid"`
	ExpireAt  time.Time    `json:"expireAt"`
	ClusterID string       `json:"clusterID"`
	Product   string       `json:"product"`
	Limits    *LimitFields `json:"limits"`
}

func (l *License) String() (string, error) {
	data, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

type LimitFields struct {
	WorkspaceMembers int `json:"workspaceMembers"`
	Workspaces       int `json:"workspaces"`
	AppRunnerEnvCPUs int `json:"appRunnerEnvCPUs,omitempty"`
	LicensedSeats    int `json:"licensedSeats,omitempty"`
}

func AppRunnerEnvCPULimit(l License) (int, error) {
	if l.Limits == nil {
		return 0, ErrAppRunnerEnvCPULimitAbsent
	}
	if l.Limits.AppRunnerEnvCPUs < 0 {
		return 0, errors.New("app-runner environment CPU limit must not be negative")
	}
	if l.Limits.AppRunnerEnvCPUs == 0 {
		return defaultAppRunnerEnvCPUCores, nil
	}
	return l.Limits.AppRunnerEnvCPUs, nil
}

type OfflineCode struct {
	License License
	Sign    []byte
}

func (o OfflineCode) String() (string, error) {
	licenseStr, err := o.License.String()
	if err != nil {
		return "", err
	}
	offlineCodeBytes := append(append([]byte(licenseStr), []byte(":::")...), o.Sign...)
	offlineCode := b64.StdEncoding.EncodeToString(offlineCodeBytes)
	return offlineCode, nil
}

func NewOfflineCode(l License, sign []byte) OfflineCode {
	return OfflineCode{
		License: l,
		Sign:    sign,
	}
}

// StringToOfflineCode return OfflineCode, licenseStr, err
func StringToOfflineCode(s string) (OfflineCode, []byte, error) {
	data, err := b64.StdEncoding.DecodeString(s)
	if err != nil {
		return OfflineCode{}, nil, err
	}

	ss := bytes.Split(data, []byte(":::"))
	if len(ss) != 2 {
		return OfflineCode{}, nil, ErrOfflineCodeFormat
	}

	var lic License
	err = json.Unmarshal(ss[0], &lic)
	if err != nil {
		return OfflineCode{}, ss[0], ErrOfflineCodeFormat
	}
	return OfflineCode{
		License: lic,
		Sign:    ss[1],
	}, ss[0], nil
}
