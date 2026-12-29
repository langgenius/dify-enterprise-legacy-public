package plugincrd

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"

	plugincrdv1 "github.com/langgenius/dify-enterprise/pkg/apis/plugincrd/v1"
)

func difyPlugin(name string) *plugincrdv1.DifyPlugin {
	return &plugincrdv1.DifyPlugin{ObjectMeta: metav1.ObjectMeta{Namespace: "plugins", Name: name}}
}

func TestDeleteDifyPlugins(t *testing.T) {
	dps := []*plugincrdv1.DifyPlugin{difyPlugin("a"), difyPlugin("b"), difyPlugin("c")}
	gr := schema.GroupResource{Group: "enterprise.dify.ai", Resource: "difyplugins"}

	t.Run("deletes every instance", func(t *testing.T) {
		var deleted []string
		err := deleteDifyPlugins(context.Background(), dps, func(_ context.Context, namespace, name string) error {
			deleted = append(deleted, namespace+"/"+name)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"plugins/a", "plugins/b", "plugins/c"}, deleted)
	})

	t.Run("an instance already gone counts as deleted", func(t *testing.T) {
		var deleted []string
		err := deleteDifyPlugins(context.Background(), dps, func(_ context.Context, _ string, name string) error {
			if name == "a" {
				return apierrors.NewNotFound(gr, name)
			}
			deleted = append(deleted, name)
			return nil
		})
		require.NoError(t, err)
		assert.Equal(t, []string{"b", "c"}, deleted)
	})

	t.Run("a failure does not stop the remaining deletions", func(t *testing.T) {
		boom := errors.New("apiserver unavailable")
		var attempted []string
		err := deleteDifyPlugins(context.Background(), dps, func(_ context.Context, _ string, name string) error {
			attempted = append(attempted, name)
			if name == "a" || name == "c" {
				return boom
			}
			return nil
		})
		require.Error(t, err)
		assert.ErrorIs(t, err, boom)
		assert.Contains(t, err.Error(), "plugins/a")
		assert.Contains(t, err.Error(), "plugins/c")
		assert.NotContains(t, err.Error(), "plugins/b")
		assert.Equal(t, []string{"a", "b", "c"}, attempted)
	})

	t.Run("no instances", func(t *testing.T) {
		err := deleteDifyPlugins(context.Background(), nil, func(context.Context, string, string) error {
			t.Fatal("must not be called")
			return nil
		})
		require.NoError(t, err)
	})
}
