/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package v1

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DifyPluginSpec defines the desired state of DifyPlugin.
type DifyPluginSpec struct {
	SkipBuild            bool    `json:"skipBuild,omitempty"`
	Builder              Builder `json:"builder"`
	Runner               Runner  `json:"runner"`
	GatewayImage         string  `json:"gatewayImage,omitempty"`
	CustomServiceAccount string  `json:"customServiceAccount,omitempty"`
	RunnerServiceAccount string  `json:"runnerServiceAccount,omitempty"`
	AWSCliImage          string  `json:"awsCliImage,omitempty"`

	NodeSelector map[string]string           `json:"nodeSelector,omitempty"`
	Affinity     *corev1.Affinity            `json:"affinity,omitempty"`
	Tolerations  []corev1.Toleration         `json:"tolerations,omitempty"`
	Resources    corev1.ResourceRequirements `json:"resources,omitempty"`

	// RolloutTime can be manually set to schedule an upgrade
	// when env and resource configs are applied to deployment
	RolloutTime     *metav1.Time            `json:"rolloutTime,omitempty"`
	SecurityContext *corev1.SecurityContext `json:"securityContext,omitempty"`
}

type Storage struct {
	S3 S3 `json:"s3"`
}

type S3 struct {
	Region         string `json:"region"`
	AccessKey      string `json:"accessKey"`
	SecretKey      string `json:"secretKey"`
	Endpoint       string `json:"endpoint,omitempty"`
	ForcePathStyle bool   `json:"forcePathStyle,omitempty"`
	Bucket         string `json:"bucket"`
	UseIamRole     bool   `json:"useIamRole,omitempty"`
	UseAws         bool   `json:"useAws,omitempty"`
}

type Builder struct {
	Name              string            `json:"name,omitempty"`
	Config            map[string]string `json:"config,omitempty"`
	GithubAction      GithubAction      `json:"githubAction,omitempty"`
	Kaniko            Kaniko            `json:"kaniko,omitempty"`
	Secret            string            `json:"secret,omitempty"`
	ImageRepo         string            `json:"imageRepo"`
	EcrRegion         string            `json:"ecrRegion,omitempty"`
	InsecureImageRepo bool              `json:"insecureImageRepo,omitempty"`
}

type GithubAction struct {
	Image             string     `json:"image"`
	App               *GithubApp `json:"app,omitempty"`
	RepoName          string     `json:"repoName"`
	ActionFilename    string     `json:"actionFilename"`
	Branch            string     `json:"branch"`
	LocalS3           S3         `json:"localS3"`
	RemoteS3          S3         `json:"remoteS3"`
	CtxPath           string     `json:"ctxPath"`
	Registry          Registry   `json:"registry"`
	OrgName           string     `json:"orgName,omitempty"`
	AuthMethod        string     `json:"authMethod,omitempty"`
	GithubAccessToken string     `json:"githubAccessToken,omitempty"`
}

type GithubApp struct {
	AppID          int64  `json:"appId"`
	InstallationID int64  `json:"installationId"`
	PrivateKeyFile string `json:"privateKeyFile,omitempty"`
}

type Lambda struct {
	Image             string   `json:"image"`
	Region            string   `json:"region"`
	AccessKey         string   `json:"accessKey"`
	SecretKey         string   `json:"secretKey"`
	FuntionMemorySize int      `json:"functionMemorySize"`
	Registry          Registry `json:"registry"`
	FunctionName      string   `json:"functionName"`
	FunctionTimeout   int      `json:"functionTimeout"`
	KeepAliveDuration int      `json:"keepAliveDuration"`
}

type Kaniko struct {
	Image     string   `json:"image"`
	LocalS3   S3       `json:"localS3"`
	CtxPath   string   `json:"ctxPath"`
	HttpProxy string   `json:"httpProxy,omitempty"`
	Registry  Registry `json:"registry"`
	UseAWSIam bool     `json:"useAwsIam,omitempty"`
}

type K8sPod struct {
	Image   string          `json:"image"`
	Replica int             `json:"replica"`
	Ingress *IngressConfig  `json:"ingress,omitempty"`
	Env     []corev1.EnvVar `json:"env,omitempty"`
	// Injections are owned by plugin-connector, which replaces the whole list.
	// +listType=map
	// +listMapKey=name
	Injections []PodInjection `json:"injections,omitempty"`
}

// PodInjection adds init containers and volumes to the runner pod, and mounts
// and env to the dify-plugin container. Env is prepended, so K8sPod.Env wins.
// Init containers without securityContext or resources inherit the plugin's.
type PodInjection struct {
	// +kubebuilder:validation:MinLength=1
	Name           string               `json:"name"`
	InitContainers []corev1.Container   `json:"initContainers,omitempty"`
	Volumes        []corev1.Volume      `json:"volumes,omitempty"`
	VolumeMounts   []corev1.VolumeMount `json:"volumeMounts,omitempty"`
	Env            []corev1.EnvVar      `json:"env,omitempty"`
}

type IngressConfig struct {
	IngressClassName string `json:"ingressClassName,omitempty"`
	Host             string `json:"host"`
	Protocol         string `json:"protocol"`
}
type Runner struct {
	Name          string            `json:"name,omitempty"`
	Config        map[string]string `json:"config,omitempty"`
	DaemonURL     string            `json:"daemonURL"`
	Lambda        Lambda            `json:"lambda,omitempty"`
	K8sPod        K8sPod            `json:"k8sPod,omitempty"`
	Secret        string            `json:"secret,omitempty"`
	GatewayConfig string            `json:"gatewayConfig,omitempty"`
}

type Registry struct {
	ImagePrefix string `json:"imagePrefix"`
	ImageName   string `json:"imageName"`
	ImageTag    string `json:"imageTag"`
}

type PluginState string

const (
	BuilderKaniko = "kaniko"
	BuilderGithub = "github"
	BuilderNone   = "none"
	RunnerK8s     = "k8s"
	RunnerLambda  = "lambda"
)

var (
	PluginStateInit           PluginState = "Init"
	PluginStateBuilding       PluginState = "Building"
	PluginStateBuildCompleted PluginState = "BuildCompleted"
	PluginStateBuildFailed    PluginState = "BuildFailed"
	PluginStateCreating       PluginState = "Creating"
	PluginStateRunning        PluginState = "Running"
	PluginStateUnhealthy      PluginState = "Unhealthy"
	PluginStateError          PluginState = "Error"
	PluginStateUpgrading      PluginState = "Upgrading"
	PluginStateScaling        PluginState = "Scaling"
	PluginStateWaitingImage   PluginState = "WaitingImage"
)

// DifyPluginStatus defines the observed state of DifyPlugin.
type DifyPluginStatus struct {
	State PluginState `json:"state"`
	// Message carries human-readable detail for the current state.
	Message         string       `json:"message,omitempty"`
	BuildEndAt      *metav1.Time `json:"buildEndAt,omitempty"`
	Ready           string       `json:"ready,omitempty"`
	Endpoint        string       `json:"endpoint,omitempty"`
	LastRolloutTime *metav1.Time `json:"lastRolloutTime,omitempty"`
	// Replicas is the number of pods observed from the runner Deployment (Kubernetes runner only). Used by the scale subresource.
	Replicas int32 `json:"replicas,omitempty"`
	// Selector is the label selector for runner pods, in serialized form (for scale subresource / HPA).
	Selector string `json:"selector,omitempty"`
}

// +genclient
// +genclient:noStatus
// +genclient:method=GetScale,verb=get,subresource=scale,result=k8s.io/api/autoscaling/v1.Scale
// +genclient:method=UpdateScale,verb=update,subresource=scale,input=k8s.io/api/autoscaling/v1.Scale,result=k8s.io/api/autoscaling/v1.Scale
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object
// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:subresource:scale:specpath=.spec.runner.k8sPod.replica,statuspath=.status.replicas,selectorpath=.status.selector
// +kubebuilder:resource:scope=Namespaced,shortName=dp
// +kubebuilder:printcolumn:name="Status",type=string,JSONPath=`.status.state`
// +kubebuilder:printcolumn:name="Endpoint",type=string,JSONPath=`.status.endpoint`
// +kubebuilder:printcolumn:name="BuildAt",type=date,JSONPath=`.status.buildEndAt`
// +kubebuilder:printcolumn:name="Ready",type=string,JSONPath=`.status.ready`
// +kubebuilder:printcolumn:name="Replicas",type=integer,JSONPath=`.status.replicas`

// DifyPlugin is the Schema for the difyplugins API.
type DifyPlugin struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   DifyPluginSpec   `json:"spec"`
	Status DifyPluginStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true
// +k8s:deepcopy-gen:interfaces=k8s.io/apimachinery/pkg/runtime.Object

// DifyPluginList contains a list of DifyPlugin.
type DifyPluginList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []DifyPlugin `json:"items"`
}

func init() {
	SchemeBuilder.Register(&DifyPlugin{}, &DifyPluginList{})
}
