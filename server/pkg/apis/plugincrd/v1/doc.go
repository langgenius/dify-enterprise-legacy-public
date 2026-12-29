// +k8s:deepcopy-gen=package

// +groupName=enterprise.dify.ai
package v1

import "k8s.io/apimachinery/pkg/runtime/schema"

func Resource(resource string) schema.GroupResource {
	return SchemeGroupVersion.WithResource(resource).GroupResource()
}
