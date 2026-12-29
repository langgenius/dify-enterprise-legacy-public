package podlogs

import (
	"context"

	v1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

var (
	defaultLogSizeLimit int64 = 65536
)

type PodLogUsecase struct {
	clientset kubernetes.Interface
}

type PodLogOptions struct {
	LimitBytes *int64
	Previous   bool
}

func NewPodLogUsecase(clientset *kubernetes.Clientset) *PodLogUsecase {
	return &PodLogUsecase{
		clientset: clientset,
	}
}

func (p *PodLogUsecase) LogPod(
	ctx context.Context,
	namespace,
	name,
	containerName string,
	opts PodLogOptions,
) (string, error) {
	if opts.LimitBytes == nil {
		opts.LimitBytes = &defaultLogSizeLimit
	}

	resp := p.clientset.CoreV1().Pods(namespace).GetLogs(name, &v1.PodLogOptions{
		Container:  containerName,
		LimitBytes: opts.LimitBytes,
		Previous:   opts.Previous,
	}).Do(ctx)

	body, err := resp.Raw()
	if err != nil {
		return "", err
	}
	return string(body), nil

}
