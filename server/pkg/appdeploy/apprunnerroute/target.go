package apprunnerroute

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"time"
)

const (
	TargetKindK8sService = "k8s_service"
	TargetKindDirect     = "direct"
	RouteCacheMaxAge     = time.Minute
)

type RouteTarget struct {
	Kind           string `json:"kind"`
	Namespace      string `json:"namespace,omitempty"`
	ServiceName    string `json:"service_name,omitempty"`
	ServicePort    int32  `json:"service_port,omitempty"`
	DirectUpstream string `json:"direct_upstream,omitempty"`
}

var ErrInvalidRouteTarget = errors.New("apprunnerroute: invalid app-runner route target")

func (t RouteTarget) Upstream() (string, error) {
	switch t.Kind {
	case TargetKindK8sService:
		if strings.TrimSpace(t.ServiceName) == "" || strings.TrimSpace(t.Namespace) == "" || t.ServicePort <= 0 {
			return "", ErrInvalidRouteTarget
		}
		return t.ServiceName + "." + t.Namespace + ".svc.cluster.local:" +
			strconv.FormatInt(int64(t.ServicePort), 10), nil
	case TargetKindDirect:
		upstream := strings.TrimSpace(t.DirectUpstream)
		if err := ValidateDirectUpstream(upstream); err != nil {
			return "", err
		}
		return upstream, nil
	default:
		return "", ErrInvalidRouteTarget
	}
}

func ValidateDirectUpstream(upstream string) error {
	upstream = strings.TrimSpace(upstream)
	if upstream == "" || strings.Contains(upstream, "://") {
		return ErrInvalidRouteTarget
	}
	host, portText, err := net.SplitHostPort(upstream)
	if err != nil {
		return ErrInvalidRouteTarget
	}
	if strings.TrimSpace(host) == "" || strings.ContainsAny(host, " \t\r\n/?#@") {
		return ErrInvalidRouteTarget
	}
	port, err := strconv.Atoi(portText)
	if err != nil || port <= 0 || port > 65535 {
		return ErrInvalidRouteTarget
	}
	return nil
}
