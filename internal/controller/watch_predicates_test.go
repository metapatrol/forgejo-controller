package controller

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

// The User's watch on its Secrets exists for one event only. Passing updates
// would answer every Secret write a reconcile makes with another reconcile.
func TestSecretDeletedPassesOnlyDeletion(t *testing.T) {
	p := secretDeleted()
	s := &corev1.Secret{}
	if p.Create(event.CreateEvent{Object: s}) {
		t.Error("create passed")
	}
	if p.Update(event.UpdateEvent{ObjectOld: s, ObjectNew: s}) {
		t.Error("update passed")
	}
	if p.Generic(event.GenericEvent{Object: s}) {
		t.Error("generic passed")
	}
	if !p.Delete(event.DeleteEvent{Object: s}) {
		t.Error("delete did not pass")
	}
}
