// SPDX-FileCopyrightText: (C) 2025 Intel Corporation
// SPDX-License-Identifier: Apache-2.0

package clientfaults_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"
	"unsafe"

	. "github.com/onsi/gomega"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	fakedynamic "k8s.io/client-go/dynamic/fake"
	clienttesting "k8s.io/client-go/testing"

	configv1 "github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/output/generated/apis/config.tsm.tanzu.vmware.com/v1"
	gnsv1 "github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/output/generated/apis/gns.tsm.tanzu.vmware.com/v1"
	rootv1 "github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/output/generated/apis/root.tsm.tanzu.vmware.com/v1"
	fakeclientset "github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/output/generated/client/clientset/versioned/fake"
	nexus_client "github.com/vmware-tanzu/graph-framework-for-microservices/compiler/example/output/generated/nexus-client"
)

func newConfig(t *testing.T) (*nexus_client.Clientset, *nexus_client.RootRoot, *nexus_client.ConfigConfig) {
	t.Helper()
	g := NewWithT(t)
	client := nexus_client.NewFakeClient()
	root, err := client.AddRootRoot(context.TODO(), &rootv1.Root{})
	g.Expect(err).NotTo(HaveOccurred())
	cfg, err := root.AddConfig(context.TODO(), &configv1.Config{ObjectMeta: metav1.ObjectMeta{Name: "cfg"}})
	g.Expect(err).NotTo(HaveOccurred())
	return client, root, cfg
}

// patchFaults makes every patch of Config objects on the client's base clientset fail with err.
func patchFaults(t *testing.T, client *nexus_client.Clientset, err error) *int {
	t.Helper()
	field := reflect.ValueOf(client).Elem().FieldByName("baseClient")
	base := reflect.NewAt(field.Type(), unsafe.Pointer(field.UnsafeAddr())).Elem().Interface().(*fakeclientset.Clientset)
	calls := 0
	base.PrependReactor("patch", "configs", func(clienttesting.Action) (bool, runtime.Object, error) {
		calls++
		return true, nil, err
	})
	return &calls
}

// A status write to an object that does not exist can never succeed. It must come back at once as a
// NotFound the caller can test for, not block for minutes and then kill the process.
func TestSetStatusOfMissingObjectReturnsNotFound(t *testing.T) {
	g := NewWithT(t)
	_, _, cfg := newConfig(t)
	gns, err := cfg.AddGNS(context.TODO(), &gnsv1.Gns{ObjectMeta: metav1.ObjectMeta{Name: "gns"}})
	g.Expect(err).NotTo(HaveOccurred())

	start := time.Now()
	err = gns.SetState(context.TODO(), &gnsv1.GnsState{Temperature: 1, Working: true})
	g.Expect(err).To(HaveOccurred())
	g.Expect(nexus_client.IsNotFound(err)).To(BeTrue(), "got %v", err)
	g.Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
}

// A failed update must report its error and leave the object alone. It used to delete the object.
func TestFailedUpdateDoesNotDeleteObject(t *testing.T) {
	for name, fault := range map[string]error{
		"invalid":   k8serrors.NewInvalid(schema.GroupKind{Group: "config.tsm.tanzu.vmware.com", Kind: "Config"}, "cfg", nil),
		"forbidden": k8serrors.NewForbidden(schema.GroupResource{Resource: "configs"}, "cfg", errors.New("denied")),
		"notfound":  k8serrors.NewNotFound(schema.GroupResource{Resource: "configs"}, "cfg"),
	} {
		t.Run(name, func(t *testing.T) {
			g := NewWithT(t)
			client, root, cfg := newConfig(t)
			calls := patchFaults(t, client, fault)

			cfg.Spec.CuOption = "changed"
			start := time.Now()
			err := cfg.Update(context.TODO())

			g.Expect(err).To(HaveOccurred())
			g.Expect(k8serrors.ReasonForError(err)).To(Equal(k8serrors.ReasonForError(fault)))
			g.Expect(*calls).To(Equal(1), "a permanent error must not be retried")
			g.Expect(time.Since(start)).To(BeNumerically("<", 5*time.Second))
			_, err = root.GetConfig(context.TODO())
			g.Expect(err).NotTo(HaveOccurred(), "the object must survive a failed update")
		})
	}
}

// Transient errors are retried, but only for as long as the caller's context allows.
func TestTransientUpdateErrorIsRetriedUntilContextEnds(t *testing.T) {
	g := NewWithT(t)
	client, root, cfg := newConfig(t)
	calls := patchFaults(t, client, k8serrors.NewServiceUnavailable("down"))

	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	cfg.Spec.CuOption = "changed"
	start := time.Now()
	err := cfg.Update(ctx)

	g.Expect(err).To(MatchError(context.DeadlineExceeded))
	g.Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second), "the 5s retry sleep must not outlive the context")
	g.Expect(*calls).To(BeNumerically(">=", 1))
	_, err = root.GetConfig(context.TODO())
	g.Expect(err).NotTo(HaveOccurred(), "the object must survive")
}

func TestUpdateOfCancelledContextReturnsPromptly(t *testing.T) {
	g := NewWithT(t)
	client, root, cfg := newConfig(t)
	patchFaults(t, client, k8serrors.NewServiceUnavailable("down"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	start := time.Now()
	err := cfg.Update(ctx)
	g.Expect(err).To(MatchError(context.Canceled))
	g.Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second))
	_, err = root.GetConfig(context.TODO())
	g.Expect(err).NotTo(HaveOccurred())
}

func statusFaults(client *nexus_client.Clientset, errs ...error) *int {
	calls := 0
	client.DynamicClient.(*fakedynamic.FakeDynamicClient).PrependReactor("update", "gnses", func(clienttesting.Action) (bool, runtime.Object, error) {
		calls++
		if calls <= len(errs) {
			return true, nil, errs[calls-1]
		}
		return false, nil, nil
	})
	return &calls
}

func newGns(t *testing.T) (*nexus_client.Clientset, *nexus_client.GnsGns) {
	t.Helper()
	g := NewWithT(t)
	client, _, cfg := newConfig(t)
	gns, err := cfg.AddGNS(context.TODO(), &gnsv1.Gns{ObjectMeta: metav1.ObjectMeta{Name: "gns"}})
	g.Expect(err).NotTo(HaveOccurred())
	return client, gns
}

func TestSetStatusRetriesConflicts(t *testing.T) {
	g := NewWithT(t)
	client, gns := newGns(t)
	calls := statusFaults(client, k8serrors.NewConflict(schema.GroupResource{Resource: "gnses"}, "gns", errors.New("stale")))

	err := gns.SetState(context.TODO(), &gnsv1.GnsState{Temperature: 1})
	g.Expect(*calls).To(Equal(2), "one conflict, then the retry")
	g.Expect(nexus_client.IsNotFound(err)).To(BeTrue(), "the fake dynamic client holds no object, so the retry ends in NotFound, got %v", err)
}

func TestSetStatusStopsWhenObjectWasRecreated(t *testing.T) {
	g := NewWithT(t)
	client, gns := newGns(t)
	calls := statusFaults(client, k8serrors.NewConflict(schema.GroupResource{Resource: "gnses"}, "gns", errors.New("stale")))
	gns.Gns.UID = "old-uid"

	err := gns.SetState(context.TODO(), &gnsv1.GnsState{Temperature: 1})
	g.Expect(nexus_client.IsNotFound(err)).To(BeTrue(), "got %v", err)
	g.Expect(*calls).To(Equal(1), "a different UID means the object is gone: no second write")
}

func TestSetStatusPermanentErrorIsNotRetried(t *testing.T) {
	g := NewWithT(t)
	client, gns := newGns(t)
	calls := statusFaults(client, k8serrors.NewForbidden(schema.GroupResource{Resource: "gnses"}, "gns", errors.New("denied")))

	start := time.Now()
	err := gns.SetState(context.TODO(), &gnsv1.GnsState{Temperature: 1})
	g.Expect(k8serrors.IsForbidden(err)).To(BeTrue(), "got %v", err)
	g.Expect(*calls).To(Equal(1))
	g.Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second))
}

func TestSetStatusStopsWithContext(t *testing.T) {
	g := NewWithT(t)
	client, gns := newGns(t)
	conflict := k8serrors.NewConflict(schema.GroupResource{Resource: "gnses"}, "gns", errors.New("stale"))
	statusFaults(client, conflict, conflict, conflict, conflict, conflict)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := gns.SetState(ctx, &gnsv1.GnsState{Temperature: 1})
	g.Expect(err).To(MatchError(context.DeadlineExceeded))
	g.Expect(time.Since(start)).To(BeNumerically("<", 3*time.Second), "the 1s retry sleep must not outlive the context")
}
