package kube

import v1 "k8s.io/api/core/v1"

func PodHasLogs(pod *v1.Pod) bool {
	return pod.Status.Phase == v1.PodRunning || pod.Status.Phase == v1.PodFailed || pod.Status.Phase == v1.PodSucceeded
}
