/*
Copyright 2025 The KubeFleet Authors.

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

package v1beta1

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/crossplane/crossplane-runtime/v2/pkg/test"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/tools/events"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clusterv1beta1 "go.goms.io/fleet/apis/cluster/v1beta1"
	placementv1beta1 "go.goms.io/fleet/apis/placement/v1beta1"
	"go.goms.io/fleet/pkg/utils"
	"go.goms.io/fleet/pkg/utils/controller"
	"go.goms.io/fleet/pkg/utils/labels"
)

const (
	namespace1 = "fleet-member-mc1"
	namespace2 = "fleet-member-mc2"
	namespace3 = "fleet-member-mc3"

	clusterPropertyName1  = "cluster-property-1"
	clusterPropertyName2  = "cluster-property-2"
	clusterPropertyValue1 = "property-value-1"
	clusterPropertyValue2 = "property-value-2"

	propertyProviderConditionType1    = "ProviderConditionType1"
	propertyProviderConditionStatus1  = metav1.ConditionTrue
	propertyProviderConditionReason1  = "ProviderConditionReason1"
	propertyProviderConditionMessage1 = "property provider condition 1 message"
	propertyProviderConditionType2    = "ProviderConditionType2"
	propertyProviderConditionStatus2  = metav1.ConditionFalse
	propertyProviderConditionReason2  = "ProviderConditionReason2"
	propertyProviderConditionMessage2 = "property provider condition 2 message"
)

func TestEnsureMemberNameLabel(t *testing.T) {
	tests := map[string]struct {
		r             *Reconciler
		memberCluster *clusterv1beta1.MemberCluster
		wantLabels    map[string]string
		wantErr       string
	}{
		"name and alias labels already present with correct values": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the labels are already correct")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
			},
		},
		// The alias is the admin's to rename: unlike the name label, a different value is left
		// alone rather than reasserted, since the alias exists precisely so that a selector can
		// follow a role while the cluster behind it changes.
		"an alias renamed by an admin is not reverted": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the alias was deliberately renamed")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "bravelion",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "bravelion",
			},
		},
		"no labels at all": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
			},
		},
		"labels exist but name label is missing": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						"existing-label": "value",
					},
				},
			},
			wantLabels: map[string]string{
				"existing-label":                   "value",
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
			},
		},
		"label present with wrong value": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel: "wrong-name",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
			},
		},
		// The day-2 scenario: a member cluster labeled by the controller before the alias existed.
		// Only the alias branch has anything to do, and it alone must drive the update.
		"name label correct, alias absent, alias alone drives the update": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel: "mc1",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
			},
		},
		"location label present, region label absent: region is seeded from location": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						labels.AzureLocationLabel: "eastus",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
				labels.AzureLocationLabel:          "eastus",
				corev1.LabelTopologyRegion:         "eastus",
			},
		},
		// The day-2 scenario for the region label: a member cluster labeled by the controller
		// before the region label was seeded. Only the region branch has anything to do, and it
		// alone must drive the update; the update failure below proves that the update is issued.
		"name and alias labels correct, region label absent: region alone drives the update": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(errors.New("update failed")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
						labels.AzureLocationLabel:          "eastus",
					},
				},
			},
			wantErr: "update failed",
		},
		// Like the alias, the region label is seeded rather than reasserted: a value set by an
		// admin (or any other writer) is left alone, even if it differs from the location.
		"region label already present with a different value is not overwritten": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the region label is already present")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
						labels.AzureLocationLabel:          "eastus",
						corev1.LabelTopologyRegion:         "us-east",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
				labels.AzureLocationLabel:          "eastus",
				corev1.LabelTopologyRegion:         "us-east",
			},
		},
		"region label already matches the location label": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the labels are already correct")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
						labels.AzureLocationLabel:          "eastus",
						corev1.LabelTopologyRegion:         "eastus",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
				labels.AzureLocationLabel:          "eastus",
				corev1.LabelTopologyRegion:         "eastus",
			},
		},
		"location label present but empty: region label is not seeded": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the location label is empty")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
						labels.AzureLocationLabel:          "",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
				labels.AzureLocationLabel:          "",
			},
		},
		"location label absent: an existing region label is left alone": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: test.NewMockUpdateFn(fmt.Errorf("update should not be called when the location label is absent")),
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
					Labels: map[string]string{
						placementv1beta1.MemberNameLabel:   "mc1",
						placementv1beta1.ClusterAliasLabel: "mc1",
						corev1.LabelTopologyRegion:         "us-east",
					},
				},
			},
			wantLabels: map[string]string{
				placementv1beta1.MemberNameLabel:   "mc1",
				placementv1beta1.ClusterAliasLabel: "mc1",
				corev1.LabelTopologyRegion:         "us-east",
			},
		},
		"update error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return errors.New("update failed")
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Name: "mc1",
				},
			},
			wantErr: "update failed",
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			err := tt.r.ensureMemberNameLabel(context.Background(), tt.memberCluster)
			if tt.wantErr == "" {
				if err != nil {
					t.Errorf("ensureMemberNameLabel() = %v, want nil", err)
				}
				if diff := cmp.Diff(tt.wantLabels, tt.memberCluster.Labels); diff != "" {
					t.Errorf("ensureMemberNameLabel() labels mismatch (-want +got):\n%s", diff)
				}
			} else {
				if err == nil {
					t.Errorf("ensureMemberNameLabel() = nil, want error containing %q", tt.wantErr)
				} else if !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("ensureMemberNameLabel() = %v, want error containing %q", err, tt.wantErr)
				}
			}
		})
	}
}

func TestReconcileEnsureMemberNameLabelError(t *testing.T) {
	// This test verifies that Reconcile returns an error when ensureMemberNameLabel fails.
	// The MC already has the finalizer (so ensureFinalizer is a no-op) but no label.
	updateErr := errors.New("update failed")
	r := &Reconciler{
		Client: &test.MockClient{
			MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
				mc := obj.(*clusterv1beta1.MemberCluster)
				mc.Name = "mc1"
				mc.Finalizers = []string{placementv1beta1.MemberClusterFinalizer}
				// No labels, so ensureMemberNameLabel will attempt an update.
				return nil
			},
			MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
				return updateErr
			},
		},
		recorder: events.NewFakeRecorder(10),
	}
	result, err := r.Reconcile(context.Background(), ctrl.Request{
		NamespacedName: client.ObjectKey{Name: "mc1"},
	})
	if result != (ctrl.Result{}) {
		t.Errorf("Reconcile() result = %v, want %v", result, ctrl.Result{})
	}
	if err == nil || !strings.Contains(err.Error(), updateErr.Error()) {
		t.Errorf("Reconcile() error = %v, want error containing %q", err, updateErr.Error())
	}
}

func TestSyncNamespace(t *testing.T) {
	tests := map[string]struct {
		r                   *Reconciler
		memberCluster       *clusterv1beta1.MemberCluster
		wantedNamespaceName string
		wantedEvent         string
		wantedError         string
	}{
		"namespace doesn't exist": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{}, "")
					},
					MockCreate: func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
						return nil
					},
				},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}},
			wantedNamespaceName: namespace1,
			wantedEvent:         utils.GetEventString(corev1.EventTypeNormal, eventReasonNamespaceCreated, "Namespace was created"),
			wantedError:         "",
		},
		"namespace exists without label": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*corev1.Namespace)
						*o = corev1.Namespace{
							ObjectMeta: metav1.ObjectMeta{
								Name:   namespace1,
								Labels: map[string]string{},
							},
						}
						return nil
					},
					MockPatch: func(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
						return nil
					},
				},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}},
			wantedNamespaceName: namespace1,
			wantedEvent:         utils.GetEventString(corev1.EventTypeNormal, eventReasonNamespacePatched, "Namespace was patched"),
			wantedError:         "",
		},
		"namespace exists with label": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*corev1.Namespace)
						*o = corev1.Namespace{
							ObjectMeta: metav1.ObjectMeta{
								Name:   namespace1,
								Labels: map[string]string{placementv1beta1.FleetResourceLabelKey: "true"},
							},
						}
						return nil
					},
				},
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}},
			wantedNamespaceName: namespace1,
			wantedError:         "",
		},
		"namespace create error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{}, "")
					},
					MockCreate: func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
						return errors.New("namespace cannot be created")
					},
				},
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc3"}},
			wantedNamespaceName: "",
			wantedError:         "namespace cannot be created",
		},
		"namespace get error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return errors.New("namespace cannot be retrieved")
					},
				},
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc4"}},
			wantedNamespaceName: "",
			wantedError:         "namespace cannot be retrieved",
		},
		"namespace patch error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*corev1.Namespace)
						*o = corev1.Namespace{
							ObjectMeta: metav1.ObjectMeta{
								Name:   namespace1,
								Labels: map[string]string{},
							},
						}
						return nil
					},
					MockPatch: func(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
						return errors.New("namespace cannot be patched")
					},
				},
			},
			memberCluster:       &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}},
			wantedNamespaceName: "",
			wantedError:         "namespace cannot be patched",
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			got, err := tt.r.syncNamespace(context.Background(), tt.memberCluster)
			if tt.r.recorder != nil {
				fakeRecorder := tt.r.recorder.(*events.FakeRecorder)
				event := <-fakeRecorder.Events
				if event != tt.wantedEvent {
					t.Errorf("emitted event %v, want %v", event, tt.wantedEvent)
				}
			}
			if tt.wantedError == "" {
				if err != nil {
					t.Errorf("syncNamespace() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantedError) {
				t.Errorf("syncNamespace() error = %v, want error containing %q", err, tt.wantedError)
			}
			if got != tt.wantedNamespaceName {
				t.Errorf("syncNamespace() = %q, want %q", got, tt.wantedNamespaceName)
			}
		})
	}
}

func TestSyncRole(t *testing.T) {
	expectedMemberCluster1 := clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc2"}}
	expectedMemberCluster2 := clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc3"}}
	expectedEvent1 := utils.GetEventString(corev1.EventTypeNormal, eventReasonRoleUpdated, "role was updated")
	expectedEvent2 := utils.GetEventString(corev1.EventTypeNormal, eventReasonRoleCreated, "role was created")

	tests := map[string]struct {
		r              *Reconciler
		memberCluster  *clusterv1beta1.MemberCluster
		namespaceName  string
		wantedRoleName string
		wantedEvent    string
		wantedError    string
	}{
		"role exists but no diff": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*rbacv1.Role)
						*o = rbacv1.Role{
							TypeMeta: metav1.TypeMeta{
								Kind:       "Role",
								APIVersion: rbacv1.SchemeGroupVersion.String(),
							},
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-role-mc1",
								Namespace: namespace1,
							},
							Rules: []rbacv1.PolicyRule{utils.FleetClusterRule, utils.FleetPlacementRule, utils.FleetNetworkRule, utils.EventRule, utils.EventsK8sIoRule},
						}
						return nil
					},
				},
			},
			memberCluster:  &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}},
			namespaceName:  namespace1,
			wantedRoleName: "fleet-role-mc1",
			wantedError:    "",
		},
		"role exists but with diff": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*rbacv1.Role)
						*o = rbacv1.Role{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-role-mc2",
								Namespace: namespace2,
							},
						}
						return nil
					},
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return nil
					},
				},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster:  &expectedMemberCluster1,
			namespaceName:  namespace2,
			wantedRoleName: "fleet-role-mc2",
			wantedEvent:    expectedEvent1,
			wantedError:    "",
		},
		"role doesn't exist": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{Group: "", Resource: "Namespace"}, "namespace")
					},
					MockCreate: func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
						return nil
					},
				},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster:  &expectedMemberCluster2,
			namespaceName:  namespace3,
			wantedRoleName: "fleet-role-mc3",
			wantedEvent:    expectedEvent2,
			wantedError:    "",
		},
		"role create error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{Group: "", Resource: "Namespace"}, "namespace")
					},
					MockCreate: func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
						return errors.New("role cannot be created")
					}},
			},
			memberCluster:  &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc4"}},
			namespaceName:  "fleet-mc4",
			wantedRoleName: "",
			wantedError:    "role cannot be created",
		},
		"role get error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return errors.New("role cannot be retrieved")
					},
				},
			},
			memberCluster:  &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc5"}},
			namespaceName:  "fleet-mc5",
			wantedRoleName: "",
			wantedError:    "role cannot be retrieved",
		},
		"role update error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						o := obj.(*rbacv1.Role)
						*o = rbacv1.Role{
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-role-mc6",
								Namespace: "fleet-mc6",
							},
						}
						return nil
					},
					MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
						return errors.New("role cannot be updated")
					},
				},
			},
			memberCluster:  &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc6"}},
			namespaceName:  "fleet-mc6",
			wantedRoleName: "",
			wantedError:    "role cannot be updated",
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			got, err := tt.r.syncRole(context.Background(), tt.memberCluster, tt.namespaceName)
			if tt.r.recorder != nil {
				fakeRecorder := tt.r.recorder.(*events.FakeRecorder)
				event := <-fakeRecorder.Events
				if event != tt.wantedEvent {
					t.Errorf("emitted event %v, want %v", event, tt.wantedEvent)
				}
			}
			if tt.wantedError == "" {
				if err != nil {
					t.Errorf("syncRole() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantedError) {
				t.Errorf("syncRole() error = %v, want error containing %q", err, tt.wantedError)
			}
			if got != tt.wantedRoleName {
				t.Errorf("syncRole() = %q, want %q", got, tt.wantedRoleName)
			}
		})
	}
}

func TestSyncRoleBinding(t *testing.T) {
	identity := rbacv1.Subject{
		APIGroup: "rbac.authorization.k8s.io",
		Kind:     "User",
		Name:     "MemberClusterIdentity",
	}
	identityWithoutGroup := rbacv1.Subject{
		Kind: "User",
		Name: "MemberClusterIdentity",
	}

	createMock := func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
		o := obj.(*rbacv1.RoleBinding)
		if o.Name == "fleet-rolebinding-mc3" && o.Namespace == namespace3 {
			return nil
		}
		return errors.New("role binding cannot be created")
	}

	updateMock := func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
		o := obj.(*rbacv1.RoleBinding)
		if o.Name == "fleet-rolebinding-mc6" && o.Namespace == "fleet-mc6" {
			return errors.New("role binding cannot be updated")
		}
		return nil
	}

	expectedMemberCluster1 := clusterv1beta1.MemberCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "mc2"},
		Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
	}
	expectedMemberCluster2 := clusterv1beta1.MemberCluster{
		ObjectMeta: metav1.ObjectMeta{Name: "mc3"},
		Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
	}
	expectedEvent1 := utils.GetEventString(corev1.EventTypeNormal, eventReasonRoleBindingUpdated, "role binding was updated")
	expectedEvent2 := utils.GetEventString(corev1.EventTypeNormal, eventReasonRoleBindingCreated, "role binding was created")

	tests := map[string]struct {
		r             *Reconciler
		memberCluster *clusterv1beta1.MemberCluster
		namespaceName string
		roleName      string
		wantedEvent   string
		wantedError   string
	}{
		"role binding but no diff": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						roleRef := rbacv1.RoleRef{
							APIGroup: rbacv1.GroupName,
							Kind:     "Role",
							Name:     "fleet-role-mc1",
						}
						o := obj.(*rbacv1.RoleBinding)
						*o = rbacv1.RoleBinding{
							TypeMeta: metav1.TypeMeta{
								Kind:       "RoleBinding",
								APIVersion: rbacv1.SchemeGroupVersion.String(),
							},
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-rolebinding-mc1",
								Namespace: namespace1,
							},
							Subjects: []rbacv1.Subject{identity},
							RoleRef:  roleRef,
						}
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc1"},
				Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
			},
			namespaceName: namespace1,
			roleName:      "fleet-role-mc1",
			wantedError:   "",
		},
		"identity without APIGroup should not trigger roleBinding reconcile": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						roleRef := rbacv1.RoleRef{
							APIGroup: rbacv1.GroupName,
							Kind:     "Role",
							Name:     "fleet-role-mc1",
						}
						o := obj.(*rbacv1.RoleBinding)
						*o = rbacv1.RoleBinding{
							TypeMeta: metav1.TypeMeta{
								Kind:       "RoleBinding",
								APIVersion: rbacv1.SchemeGroupVersion.String(),
							},
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-rolebinding-mc1",
								Namespace: namespace1,
							},
							Subjects: []rbacv1.Subject{identity}, // Returned roleBinding has APIGroup set.
							RoleRef:  roleRef,
						}
						return nil
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc1"},
				Spec:       clusterv1beta1.MemberClusterSpec{Identity: identityWithoutGroup},
			},
			namespaceName: namespace1,
			roleName:      "fleet-role-mc1",
			wantedError:   "",
		},
		"role binding but with diff": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						roleRef := rbacv1.RoleRef{
							APIGroup: rbacv1.GroupName,
							Kind:     "Role",
							Name:     "fleet-role-mc2",
						}
						o := obj.(*rbacv1.RoleBinding)
						*o = rbacv1.RoleBinding{
							TypeMeta: metav1.TypeMeta{
								Kind:       "RoleBinding",
								APIVersion: rbacv1.SchemeGroupVersion.String(),
							},
							ObjectMeta: metav1.ObjectMeta{
								Name:      "fleet-rolebinding-mc2",
								Namespace: namespace2,
							},
							Subjects: []rbacv1.Subject{{Kind: "User", Name: "MemberClusterIdentity1"}},
							RoleRef:  roleRef,
						}
						return nil
					},
					MockUpdate: updateMock},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &expectedMemberCluster1,
			namespaceName: namespace2,
			roleName:      "fleet-role-mc2",
			wantedEvent:   expectedEvent1,
			wantedError:   "",
		},
		"role binding doesn't exist": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{Group: "", Resource: "Namespace"}, "namespace")
					},
					MockCreate: createMock},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &expectedMemberCluster2,
			namespaceName: namespace3,
			roleName:      "fleet-role-mc3",
			wantedEvent:   expectedEvent2,
			wantedError:   "",
		},
		"role binding create error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{Group: "", Resource: "Namespace"}, "namespace")
					},
					MockCreate: createMock},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc4"},
				Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
			},
			namespaceName: "fleet-mc4",
			roleName:      "fleet-role-mc4",
			wantedError:   "role binding cannot be created",
		},
		"role binding get error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return errors.New("role binding cannot be retrieved")
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc5"},
				Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
			},
			namespaceName: "fleet-mc5",
			roleName:      "fleet-role-mc5",
			wantedError:   "role binding cannot be retrieved",
		},
		"role binding update error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return nil
					},
					MockUpdate: updateMock},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc6"},
				Spec:       clusterv1beta1.MemberClusterSpec{Identity: identity},
			},
			namespaceName: "fleet-mc6",
			roleName:      "fleet-role-mc6",
			wantedError:   "role binding cannot be updated",
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			err := tt.r.syncRoleBinding(context.Background(), tt.memberCluster, tt.namespaceName, tt.roleName)
			if tt.r.recorder != nil {
				fakeRecorder := tt.r.recorder.(*events.FakeRecorder)
				event := <-fakeRecorder.Events
				if event != tt.wantedEvent {
					t.Errorf("emitted event %v, want %v", event, tt.wantedEvent)
				}
			}
			if tt.wantedError == "" {
				if err != nil {
					t.Errorf("syncRoleBinding() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantedError) {
				t.Errorf("syncRoleBinding() error = %v, want error containing %q", err, tt.wantedError)
			}
		})
	}
}

func TestSyncInternalMemberCluster(t *testing.T) {
	deleteTime := metav1.Now()
	updateMock := func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
		o := obj.(*clusterv1beta1.InternalMemberCluster)
		if o.Name == "mc3" {
			return errors.New("internal member cluster cannot be updated")
		}
		return nil
	}

	createMock := func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
		o := obj.(*clusterv1beta1.InternalMemberCluster)
		if o.Name == "mc5" {
			return errors.New("internal member cluster cannot be created")
		}
		return nil
	}

	expectedLeavingMemberCluster := clusterv1beta1.MemberCluster{
		TypeMeta:   metav1.TypeMeta{Kind: "MemberCluster", APIVersion: clusterv1beta1.GroupVersion.Version},
		ObjectMeta: metav1.ObjectMeta{Name: "mc1", UID: "mc1-UID", DeletionTimestamp: &deleteTime},
		Spec:       clusterv1beta1.MemberClusterSpec{HeartbeatPeriodSeconds: 10},
	}

	expectedMemberCluster2 := clusterv1beta1.MemberCluster{
		TypeMeta:   metav1.TypeMeta{Kind: "MemberCluster", APIVersion: clusterv1beta1.GroupVersion.String()},
		ObjectMeta: metav1.ObjectMeta{Name: "mc4", UID: "mc4-UID"},
		Spec:       clusterv1beta1.MemberClusterSpec{HeartbeatPeriodSeconds: 30},
	}

	expectedEvent1 := utils.GetEventString(corev1.EventTypeNormal, eventReasonIMCSpecUpdated, "internal member cluster spec updated")
	expectedEvent2 := utils.GetEventString(corev1.EventTypeNormal, eventReasonIMCCreated, "Internal member cluster was created")

	tests := map[string]struct {
		r                               *Reconciler
		memberCluster                   *clusterv1beta1.MemberCluster
		namespaceName                   string
		internalMemberCluster           *clusterv1beta1.InternalMemberCluster
		wantedEvent                     string
		wantedInternalMemberClusterSpec *clusterv1beta1.InternalMemberClusterSpec
		wantedError                     string
	}{
		"internal member cluster exists and spec is updated": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: updateMock},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &expectedLeavingMemberCluster,
			namespaceName: namespace1,
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Spec:       clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateJoin},
				ObjectMeta: metav1.ObjectMeta{Name: "mc1", Namespace: namespace1},
			},
			wantedEvent:                     expectedEvent1,
			wantedInternalMemberClusterSpec: &clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateLeave, HeartbeatPeriodSeconds: 10},
			wantedError:                     "",
		},
		"internal member cluster exists and spec is not updated ": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockUpdate: updateMock},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				TypeMeta:   metav1.TypeMeta{Kind: "MemberCluster", APIVersion: clusterv1beta1.GroupVersion.Version},
				ObjectMeta: metav1.ObjectMeta{Name: "mc2", UID: "mc2-UID", DeletionTimestamp: &deleteTime},
			},
			namespaceName: namespace2,
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Spec:       clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateLeave},
				ObjectMeta: metav1.ObjectMeta{Name: "mc2", Namespace: namespace2},
			},
			wantedInternalMemberClusterSpec: &clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateLeave},
			wantedError:                     "",
		},
		"internal member cluster update error": {
			r: &Reconciler{Client: &test.MockClient{
				MockUpdate: updateMock}},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{Name: "mc3", DeletionTimestamp: &deleteTime},
			},
			namespaceName: namespace3,
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Spec:       clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateJoin},
				ObjectMeta: metav1.ObjectMeta{Name: "mc3", Namespace: namespace2},
			},
			wantedInternalMemberClusterSpec: nil,
			wantedError:                     "internal member cluster cannot be updated",
		},
		"internal member cluster gets created": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockCreate: createMock},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster:                   &expectedMemberCluster2,
			namespaceName:                   "fleet-mc4",
			internalMemberCluster:           nil,
			wantedInternalMemberClusterSpec: &clusterv1beta1.InternalMemberClusterSpec{State: clusterv1beta1.ClusterStateJoin, HeartbeatPeriodSeconds: 30},
			wantedEvent:                     expectedEvent2,
			wantedError:                     "",
		},
		"internal member cluster create error": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockCreate: createMock},
			},
			memberCluster:                   &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc5"}},
			namespaceName:                   "fleet-mc5",
			internalMemberCluster:           nil,
			wantedInternalMemberClusterSpec: nil,
			wantedError:                     "internal member cluster cannot be created",
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			got, err := tt.r.syncInternalMemberCluster(context.Background(), tt.memberCluster, tt.namespaceName, tt.internalMemberCluster)
			if tt.r.recorder != nil {
				fakeRecorder := tt.r.recorder.(*events.FakeRecorder)
				event := <-fakeRecorder.Events
				if event != tt.wantedEvent {
					t.Errorf("emitted event %v, want %v", event, tt.wantedEvent)
				}
			}
			if tt.wantedInternalMemberClusterSpec != nil {
				if diff := cmp.Diff(got.Spec, *tt.wantedInternalMemberClusterSpec); diff != "" {
					t.Errorf("syncInternalMemberCluster() spec mismatch (-got, +want):\n%s", diff)
				}
			}
			if tt.wantedError == "" {
				if err != nil {
					t.Errorf("syncInternalMemberCluster() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantedError) {
				t.Errorf("syncInternalMemberCluster() error = %v, want error containing %q", err, tt.wantedError)
			}
		})
	}
}

func TestMarkMemberClusterJoined(t *testing.T) {
	recorder := events.NewFakeRecorder(1)
	memberCluster := &clusterv1beta1.MemberCluster{
		TypeMeta: metav1.TypeMeta{
			Kind:       clusterv1beta1.InternalMemberClusterKind,
			APIVersion: clusterv1beta1.GroupVersion.String(),
		},
	}
	markMemberClusterJoined(recorder, memberCluster)

	// check that the correct event is emitted
	event := <-recorder.Events
	expected := utils.GetEventString(corev1.EventTypeNormal, reasonMemberClusterJoined, "member cluster joined")
	if event != expected {
		t.Errorf("markMemberClusterJoined() emitted event %v, want %v", event, expected)
	}

	// Check expected conditions.
	expectedConditions := []metav1.Condition{
		{Type: string(clusterv1beta1.ConditionTypeMemberClusterJoined), Status: metav1.ConditionTrue, Reason: reasonMemberClusterJoined, Message: "Member cluster has successfully joined the fleet"},
	}

	for i := range expectedConditions {
		actualCondition := memberCluster.GetCondition(expectedConditions[i].Type)
		if diff := cmp.Diff(actualCondition, &expectedConditions[i], cmpopts.IgnoreTypes(time.Time{})); diff != "" {
			t.Errorf("markMemberClusterJoined() condition mismatch (-got, +want):\n%s", diff)
		}
	}
}

func TestSyncInternalMemberClusterStatus(t *testing.T) {
	now := metav1.Now()
	imcObservedGeneration := int64(1)
	mcObservedGeneration := int64(2)
	tests := map[string]struct {
		r                     *Reconciler
		internalMemberCluster *clusterv1beta1.InternalMemberCluster
		memberCluster         *clusterv1beta1.MemberCluster
		wantedMemberCluster   *clusterv1beta1.MemberCluster
	}{
		"copy with Joined condition": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               propertyProviderConditionType1,
							Status:             propertyProviderConditionStatus1,
							Reason:             propertyProviderConditionReason1,
							Message:            propertyProviderConditionMessage1,
							ObservedGeneration: imcObservedGeneration,
							LastTransitionTime: now,
						},
						{
							Type:               propertyProviderConditionType2,
							Status:             propertyProviderConditionStatus2,
							Reason:             propertyProviderConditionReason2,
							Message:            propertyProviderConditionMessage2,
							ObservedGeneration: imcObservedGeneration,
							LastTransitionTime: now,
						},
					},
					Properties: map[clusterv1beta1.PropertyName]clusterv1beta1.PropertyValue{
						clusterPropertyName1: {
							Value:           clusterPropertyValue1,
							ObservationTime: now,
						},
						clusterPropertyName2: {
							Value:           clusterPropertyValue2,
							ObservationTime: now,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("16"),
							corev1.ResourceMemory: resource.MustParse("24Gi"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("12"),
							corev1.ResourceMemory: resource.MustParse("20Gi"),
						},
						Available: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("3.6"),
							corev1.ResourceMemory: resource.MustParse("4Gi"),
						},
						ObservationTime: now,
					},
					Namespaces: map[string]string{
						"test-namespace-1": "work-1",
						"test-namespace-2": "",
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionTrue,
							Reason:             reasonMemberClusterJoined,
							ObservedGeneration: mcObservedGeneration,
						},
						{
							Type:               propertyProviderConditionType1,
							Status:             propertyProviderConditionStatus1,
							Reason:             propertyProviderConditionReason1,
							ObservedGeneration: mcObservedGeneration,
						},
						{
							Type:               propertyProviderConditionType2,
							Status:             propertyProviderConditionStatus2,
							Reason:             propertyProviderConditionReason2,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					Properties: map[clusterv1beta1.PropertyName]clusterv1beta1.PropertyValue{
						clusterPropertyName1: {
							Value:           clusterPropertyValue1,
							ObservationTime: now,
						},
						clusterPropertyName2: {
							Value:           clusterPropertyValue2,
							ObservationTime: now,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("16"),
							corev1.ResourceMemory: resource.MustParse("24Gi"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("12"),
							corev1.ResourceMemory: resource.MustParse("20Gi"),
						},
						Available: corev1.ResourceList{
							corev1.ResourceCPU:    resource.MustParse("3.6"),
							corev1.ResourceMemory: resource.MustParse("4Gi"),
						},
						ObservationTime: now,
					},
					Namespaces: map[string]string{
						"test-namespace-1": "work-1",
						"test-namespace-2": "",
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"copy with Left condition": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(2),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionFalse,
							Reason:             reasonMemberClusterLeft,
							ObservedGeneration: mcObservedGeneration,
						},
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterReadyToJoin),
							Status:             metav1.ConditionFalse,
							Reason:             reasonMemberClusterNotReadyToJoin,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"copy with Unknown condition": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionUnknown,
							Reason:             reasonMemberClusterUnknown,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"No Agent Status": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionUnknown,
							Reason:             reasonMemberClusterUnknown,
							ObservedGeneration: mcObservedGeneration,
						},
					},
				},
			},
		},
		"Internal member cluster is nil": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent: true,
				},
			},
			internalMemberCluster: nil,
			memberCluster:         &clusterv1beta1.MemberCluster{},
			wantedMemberCluster:   &clusterv1beta1.MemberCluster{},
		},
		"other agent type reported in the status and should be ignored": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.MultiClusterServiceAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionTrue,
							Reason:             reasonMemberClusterJoined,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.ServiceExportImportAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type: clusterv1beta1.MultiClusterServiceAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionFalse,
									Reason:             "Left",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"less agent type reported in the status": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionUnknown,
							Reason:             reasonMemberClusterUnknown,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"condition is not reported in the status": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type:                  clusterv1beta1.ServiceExportImportAgent,
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionUnknown,
							Reason:             reasonMemberClusterUnknown,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type:                  clusterv1beta1.ServiceExportImportAgent,
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
		"agent type is not reported in the status": {
			r: &Reconciler{
				recorder: events.NewFakeRecorder(1),
				agents: map[clusterv1beta1.AgentType]bool{
					clusterv1beta1.MemberAgent:              true,
					clusterv1beta1.ServiceExportImportAgent: true,
				},
			},
			internalMemberCluster: &clusterv1beta1.InternalMemberCluster{
				Status: clusterv1beta1.InternalMemberClusterStatus{
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: imcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type:                  clusterv1beta1.MultiClusterServiceAgent,
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
			memberCluster: &clusterv1beta1.MemberCluster{
				ObjectMeta: metav1.ObjectMeta{
					Generation: mcObservedGeneration,
				},
			},
			wantedMemberCluster: &clusterv1beta1.MemberCluster{
				Status: clusterv1beta1.MemberClusterStatus{
					Conditions: []metav1.Condition{
						{
							Type:               string(clusterv1beta1.ConditionTypeMemberClusterJoined),
							Status:             metav1.ConditionUnknown,
							Reason:             reasonMemberClusterUnknown,
							ObservedGeneration: mcObservedGeneration,
						},
					},
					ResourceUsage: clusterv1beta1.ResourceUsage{
						Capacity: corev1.ResourceList{
							corev1.ResourceCPU: resource.MustParse("100m"),
						},
						Allocatable: corev1.ResourceList{
							corev1.ResourceMemory: resource.MustParse("1Gi"),
						},
						ObservationTime: now,
					},
					AgentStatus: []clusterv1beta1.AgentStatus{
						{
							Type: clusterv1beta1.MemberAgent,
							Conditions: []metav1.Condition{
								{
									Type:               string(clusterv1beta1.AgentJoined),
									Status:             metav1.ConditionTrue,
									Reason:             "Joined",
									ObservedGeneration: mcObservedGeneration,
								},
							},
							LastReceivedHeartbeat: now,
						},
						{
							Type:                  clusterv1beta1.MultiClusterServiceAgent,
							LastReceivedHeartbeat: now,
						},
					},
				},
			},
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			tt.r.syncInternalMemberClusterStatus(tt.internalMemberCluster, tt.memberCluster)
			// Compare the entire MemberCluster status struct, ignoring time.Time fields.
			cmpOptions := cmp.Options{
				cmpopts.IgnoreFields(metav1.Condition{}, "Message", "LastTransitionTime"),
				cmpopts.SortSlices(func(c1, c2 metav1.Condition) bool {
					return c1.Type < c2.Type
				}),
				cmpopts.SortSlices(func(a1, a2 clusterv1beta1.AgentStatus) bool {
					return a1.Type < a2.Type
				}),
			}
			if diff := cmp.Diff(tt.wantedMemberCluster.Status, tt.memberCluster.Status, cmpOptions); diff != "" {
				t.Errorf("syncInternalMemberClusterStatus() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestUpdateMemberClusterStatus(t *testing.T) {
	var count int
	tests := map[string]struct {
		r                   *Reconciler
		memberCluster       *clusterv1beta1.MemberCluster
		wantedError         string
		verifyNumberOfRetry func() bool
	}{
		"update member cluster status": {
			r: &Reconciler{Client: &test.MockClient{
				MockStatusUpdate: func(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					count++
					return nil
				}},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &clusterv1beta1.MemberCluster{},
			wantedError:   "",
			verifyNumberOfRetry: func() bool {
				return count == 0
			},
		},
		"update member cluster status within cap": {
			r: &Reconciler{Client: &test.MockClient{
				MockStatusUpdate: func(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					count++
					if count == 3 {
						return nil
					}
					return apierrors.NewServerTimeout(schema.GroupResource{}, "", 1)
				}},
				recorder: events.NewFakeRecorder(10),
			},
			memberCluster: &clusterv1beta1.MemberCluster{Spec: clusterv1beta1.MemberClusterSpec{HeartbeatPeriodSeconds: int32(5)}},
			wantedError:   "",
			verifyNumberOfRetry: func() bool {
				return count == 3
			},
		},
		"error updating exceeding cap for exponential backoff": {
			r: &Reconciler{Client: &test.MockClient{
				MockStatusUpdate: func(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					count++
					return apierrors.NewServerTimeout(schema.GroupResource{}, "", 1)
				}},
				recorder: events.NewFakeRecorder(10),
			},
			memberCluster: &clusterv1beta1.MemberCluster{},
			wantedError:   "The  operation against  could not be completed at this time, please try again.",
			verifyNumberOfRetry: func() bool {
				return count > 0
			},
		},
		"error updating within cap with error different from conflict/serverTimeout": {
			r: &Reconciler{Client: &test.MockClient{
				MockStatusUpdate: func(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
					count++
					return errors.New("random update error")
				}},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &clusterv1beta1.MemberCluster{},
			wantedError:   "random update error",
			verifyNumberOfRetry: func() bool {
				return count == 0
			},
		},
	}

	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			count = -1
			err := tt.r.updateMemberClusterStatus(context.Background(), tt.memberCluster)
			if tt.wantedError == "" {
				if err != nil {
					t.Errorf("updateMemberClusterStatus() error = %v, want nil", err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tt.wantedError) {
				t.Errorf("updateMemberClusterStatus() error = %v, want error containing %q", err, tt.wantedError)
			}
			if !tt.verifyNumberOfRetry() {
				t.Error("updateMemberClusterStatus() retried an unexpected number of times")
			}
		})
	}
}

func TestHandleDelete(t *testing.T) {
	memberClusterWithFinalizer := clusterv1beta1.MemberCluster{
		ObjectMeta: metav1.ObjectMeta{
			Name:       "mc1",
			Finalizers: []string{placementv1beta1.MemberClusterFinalizer},
		},
	}
	tests := map[string]struct {
		r             *Reconciler
		memberCluster *clusterv1beta1.MemberCluster
		wantResult    ctrl.Result
		wantErr       error
	}{
		"do nothing when the mc has no finalizer": {
			r: &Reconciler{Client: &test.MockClient{},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: &clusterv1beta1.MemberCluster{},
			wantResult:    ctrl.Result{},
			wantErr:       nil,
		},
		"remove memberCluster's finalizer when the namespace does not exit": {
			r: &Reconciler{Client: &test.MockClient{
				MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
					return &apierrors.StatusError{
						ErrStatus: metav1.Status{
							Status: metav1.StatusFailure,
							Reason: metav1.StatusReasonNotFound,
						}}
				},
				MockUpdate: func(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
					// this is to verify that the update call is to remove the memberCluster finalizer
					o := obj.(*clusterv1beta1.MemberCluster)
					if o.Name != memberClusterWithFinalizer.Name || len(o.Finalizers) != 0 {
						return fmt.Errorf("unexpected MemberCluster object %+v", o)
					}
					return nil
				}},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: memberClusterWithFinalizer.DeepCopy(),
			wantResult:    ctrl.Result{},
			wantErr:       nil,
		},
		"requeue when the namespace is still deleting": {
			r: &Reconciler{Client: &test.MockClient{
				MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
					o := obj.(*corev1.Namespace)
					*o = corev1.Namespace{
						ObjectMeta: metav1.ObjectMeta{
							Name:   namespace1,
							Labels: map[string]string{placementv1beta1.FleetResourceLabelKey: "true"},
							DeletionTimestamp: &metav1.Time{
								Time: time.Now(),
							},
						},
					}
					return nil
				}},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: memberClusterWithFinalizer.DeepCopy(),
			wantResult:    ctrl.Result{RequeueAfter: time.Second},
			wantErr:       nil,
		},
		"requeue with error when the namespace is stuck in deleting for too long": {
			r: &Reconciler{Client: &test.MockClient{
				MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
					o := obj.(*corev1.Namespace)
					*o = corev1.Namespace{
						ObjectMeta: metav1.ObjectMeta{
							Name:   namespace1,
							Labels: map[string]string{placementv1beta1.FleetResourceLabelKey: "true"},
							DeletionTimestamp: &metav1.Time{
								Time: time.Now().Add(-time.Hour), //deletion stuck
							},
						},
					}
					return nil
				}},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: memberClusterWithFinalizer.DeepCopy(),
			wantResult:    ctrl.Result{RequeueAfter: time.Second},
			wantErr:       controller.ErrUnexpectedBehavior,
		},
		"Remove the namespace when the imc does not exist": {
			r: &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						if key.Namespace == "" {
							// this is to get the namespace
							o := obj.(*corev1.Namespace)
							*o = corev1.Namespace{
								ObjectMeta: metav1.ObjectMeta{
									Name:   namespace1,
									Labels: map[string]string{placementv1beta1.FleetResourceLabelKey: "true"},
								},
							}
							return nil
						}
						// this is to get the imc
						return &apierrors.StatusError{
							ErrStatus: metav1.Status{
								Status: metav1.StatusFailure,
								Reason: metav1.StatusReasonNotFound,
							},
						}
					},
					MockList: test.NewMockListFn(nil),
					MockDelete: func(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
						// this is to verify that the delete call is to remove the namespace
						o := obj.(*corev1.Namespace)
						if o.Name != namespace1 {
							return fmt.Errorf("unexpected delete namespace object %+v", o)
						}
						return nil
					},
				},
				recorder: events.NewFakeRecorder(1),
			},
			memberCluster: memberClusterWithFinalizer.DeepCopy(),
			wantResult:    ctrl.Result{RequeueAfter: time.Second},
			wantErr:       nil,
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			result, err := tt.r.handleDelete(context.Background(), tt.memberCluster)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("handleDelete() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantResult != result {
				t.Errorf("handleDelete() result = %v, wantResult %v", result, tt.wantResult)
			}
		})
	}
}

func TestSyncRolePlacementPolicyWorkRule(t *testing.T) {
	placementRule := rbacv1.PolicyRule{
		Verbs:     []string{"get", "list", "watch", "update", "patch"},
		APIGroups: []string{placementv1beta1.GroupVersion.Group},
		Resources: []string{"works", "works/status"},
	}
	baseRules := []rbacv1.PolicyRule{utils.FleetClusterRule, placementRule, utils.FleetNetworkRule, utils.EventRule, utils.EventsK8sIoRule}
	tests := map[string]struct {
		enabled   bool
		wantRules []rbacv1.PolicyRule
	}{
		"placement policy APIs disabled": {
			wantRules: baseRules,
		},
		"placement policy APIs enabled": {
			enabled:   true,
			wantRules: append(append([]rbacv1.PolicyRule{}, baseRules...), utils.FleetPlacementPolicyWorkRule),
		},
	}
	for testName, tt := range tests {
		t.Run(testName, func(t *testing.T) {
			var created *rbacv1.Role
			r := &Reconciler{
				Client: &test.MockClient{
					MockGet: func(ctx context.Context, key client.ObjectKey, obj client.Object) error {
						return apierrors.NewNotFound(schema.GroupResource{Resource: "roles"}, key.Name)
					},
					MockCreate: func(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
						created = obj.(*rbacv1.Role)
						return nil
					},
				},
				recorder:                   events.NewFakeRecorder(1),
				PlacementPolicyAPIsEnabled: tt.enabled,
			}
			if _, err := r.syncRole(context.Background(), &clusterv1beta1.MemberCluster{ObjectMeta: metav1.ObjectMeta{Name: "mc1"}}, "fleet-member-mc1"); err != nil {
				t.Fatalf("syncRole() = %v, want nil", err)
			}
			if diff := cmp.Diff(created.Rules, tt.wantRules); diff != "" {
				t.Errorf("syncRole() created role rules diff (-got, +want):\n%s", diff)
			}
		})
	}
}
