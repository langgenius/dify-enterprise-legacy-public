package controllerutils

import (
	"context"

	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func doInheritLabels(primaryObj client.Object, secondaryObj client.Object) {
	if primaryObj.GetLabels() != nil {
		for k, v := range primaryObj.GetLabels() {
			if secondaryObj.GetLabels() == nil {
				secondaryObj.SetLabels(map[string]string{k: v})
			} else {
				secondaryObj.GetLabels()[k] = v
			}
		}
	}
}

func Create(ctx context.Context, c client.Client, primaryObj client.Object, secondaryObj client.Object, inheritLabels bool, orUpdate bool) error {
	if inheritLabels {
		doInheritLabels(primaryObj, secondaryObj)
	}

	ctrl.SetControllerReference(primaryObj, secondaryObj, c.Scheme())
	err := c.Create(ctx, secondaryObj)
	if err != nil {
		if kerrors.IsAlreadyExists(err) {
			if orUpdate {
				key := types.NamespacedName{
					Namespace: secondaryObj.GetNamespace(),
					Name:      secondaryObj.GetName(),
				}
				existing := secondaryObj.DeepCopyObject().(client.Object)
				if err := c.Get(ctx, key, existing); err != nil {
					return err
				}
				secondaryObj.SetResourceVersion(existing.GetResourceVersion())
				if err := c.Update(ctx, secondaryObj); err != nil {
					return err
				}
			}
			return nil
		}
		return err
	}
	return nil
}
