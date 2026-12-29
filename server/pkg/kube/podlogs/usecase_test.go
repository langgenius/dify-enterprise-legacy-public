package podlogs

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	v1 "k8s.io/api/core/v1"
	v12 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
)

func getTestPods() []runtime.Object {
	var ret []runtime.Object
	ret = append(ret, &v1.Pod{
		ObjectMeta: v12.ObjectMeta{
			Name: "pod-1",
		},
		Spec:   v1.PodSpec{},
		Status: v1.PodStatus{},
	})
	return ret
}

func TestPodLog(t *testing.T) {
	cs := fake.NewClientset(getTestPods()...)
	usecase := &PodLogUsecase{
		clientset: cs,
	}

	ret, err := usecase.LogPod(context.Background(), "", "pod-1", "", PodLogOptions{
		Previous: true,
	})
	assert.Nil(t, err)
	assert.Equal(t, "fake logs", ret)
}
