package informers

import (
	"fmt"

	"k8s.io/apimachinery/pkg/api/meta"
)

const (
	AnnotationIndex = "annotation"
	LabelIndex      = "label"
)

func AnnotationIndexFunc(obj any) ([]string, error) {
	meta, err := meta.Accessor(obj)
	if err != nil {
		return []string{""}, fmt.Errorf("object has no meta: %v", err)
	}
	annos := meta.GetAnnotations()

	ret := make([]string, 0)
	for k, v := range annos {
		ret = append(ret, fmt.Sprintf("%s=%s", k, v))
	}
	return ret, nil
}

func LabelIndexFunc(obj any) ([]string, error) {
	meta, err := meta.Accessor(obj)
	if err != nil {
		return []string{""}, fmt.Errorf("object has no meta: %v", err)
	}
	labels := meta.GetLabels()

	ret := make([]string, 0)
	for k, v := range labels {
		ret = append(ret, fmt.Sprintf("%s=%s", k, v))
	}
	return ret, nil
}
