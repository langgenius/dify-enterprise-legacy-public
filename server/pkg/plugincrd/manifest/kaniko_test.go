package manifest

import (
	"maps"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

func TestKanikoJob_S3EndpointEnvByCredentialMode(t *testing.T) {
	const (
		region   = "us-west-2"
		endpoint = "https://s3.us-west-2.amazonaws.com"
	)
	tests := []struct {
		name      string
		useAWSIam bool
		endpoint  string
		want      map[string]string
	}{
		{
			name:      "iam with custom endpoint scopes endpoint to s3",
			useAWSIam: true,
			endpoint:  endpoint,
			want: map[string]string{
				"S3_FORCE_PATH_STYLE": "true",
				"AWS_REGION":          region,
				"AWS_ENDPOINT_URL_S3": endpoint,
			},
		},
		{
			name:      "iam without endpoint sets no endpoint",
			useAWSIam: true,
			want: map[string]string{
				"S3_FORCE_PATH_STYLE": "true",
				"AWS_REGION":          region,
			},
		},
		{
			name:     "access key with custom endpoint keeps s3 endpoint",
			endpoint: endpoint,
			want: map[string]string{
				"S3_FORCE_PATH_STYLE":   "true",
				"AWS_REGION":            region,
				"S3_ENDPOINT":           endpoint,
				"AWS_ACCESS_KEY_ID":     "ak",
				"AWS_SECRET_ACCESS_KEY": "sk",
			},
		},
		{
			name: "access key without endpoint keeps empty s3 endpoint",
			want: map[string]string{
				"S3_FORCE_PATH_STYLE":   "true",
				"AWS_REGION":            region,
				"S3_ENDPOINT":           "",
				"AWS_ACCESS_KEY_ID":     "ak",
				"AWS_SECRET_ACCESS_KEY": "sk",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plg := &plugincrdv1.DifyPlugin{}
			plg.Spec.Builder.Kaniko = plugincrdv1.Kaniko{
				UseAWSIam: tt.useAWSIam,
				LocalS3: plugincrdv1.S3{
					Region:    region,
					Endpoint:  tt.endpoint,
					AccessKey: "ak",
					SecretKey: "sk",
				},
			}
			j := &batchv1.Job{}
			j.Spec.Template.Spec.Containers = []corev1.Container{{}}

			got := map[string]string{}
			for _, e := range kanikoJob(j, plg).Spec.Template.Spec.Containers[0].Env {
				got[e.Name] = e.Value
			}
			if !maps.Equal(got, tt.want) {
				t.Fatalf("got envs %v, want %v", got, tt.want)
			}
		})
	}
}
