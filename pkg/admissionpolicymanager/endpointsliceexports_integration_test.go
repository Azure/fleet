/*
Copyright 2026 The KubeFleet Authors.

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

package admissionpolicymanager

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"

	placementv1beta1 "go.goms.io/fleet/apis/placement/v1beta1"
	"go.goms.io/fleet/pkg/utils"
)

var endpointSliceExportGVK = schema.GroupVersionKind{
	Group:   endpointSliceExportsAPIGroup,
	Version: endpointSliceExportsAPIVersion,
	Kind:    "EndpointSliceExport",
}

func newEndpointSliceExport(namespace, name string) *unstructured.Unstructured {
	obj := &unstructured.Unstructured{
		Object: map[string]any{
			"apiVersion": endpointSliceExportGVK.GroupVersion().String(),
			"kind":       endpointSliceExportGVK.Kind,
			"metadata": map[string]any{
				"namespace": namespace,
				"name":      name,
			},
			"spec": map[string]any{},
		},
	}
	obj.SetGroupVersionKind(endpointSliceExportGVK)
	return obj
}

var _ = Describe("deny EndpointSliceExport resources outside member namespaces", Ordered, func() {
	suffix := utils.RandStr()
	ordinaryNamespace := fmt.Sprintf("work-%s", suffix)
	memberNamespace := fmt.Sprintf("%s%s", utils.FleetMemberNamespacePrefix, suffix)
	forgedMemberNamespace := fmt.Sprintf("%sforged-%s", utils.FleetMemberNamespacePrefix, suffix)

	BeforeAll(func() {
		createNamespace(ordinaryNamespace)
		createNamespace(forgedMemberNamespace)
		Expect(hubUncachedClient.Create(ctx, &corev1.Namespace{
			ObjectMeta: metav1.ObjectMeta{
				Name: memberNamespace,
				Labels: map[string]string{
					placementv1beta1.FleetResourceLabelKey: "true",
				},
			},
		})).To(Succeed())

		By("waiting for the EndpointSliceExport admission policy to take effect")
		waitUntilPolicyIsEnforced(func() error {
			return hubUncachedClient.Create(ctx, newEndpointSliceExport(ordinaryNamespace, fmt.Sprintf("probe-%s", utils.RandStr())))
		}, endpointSliceExportsVAPPolicyName, endpointSliceExportsDenialMessage)
	})

	It("should deny creating an EndpointSliceExport in an ordinary namespace", func() {
		err := hubUncachedClient.Create(ctx, newEndpointSliceExport(ordinaryNamespace, fmt.Sprintf("export-%s", utils.RandStr())))
		Expect(wantDeniedByPolicy(err, endpointSliceExportsVAPPolicyName, endpointSliceExportsDenialMessage)).To(Succeed())
	})

	It("should deny a fleet-member-prefixed namespace without the Fleet ownership label", func() {
		err := hubUncachedClient.Create(ctx, newEndpointSliceExport(forgedMemberNamespace, fmt.Sprintf("export-%s", utils.RandStr())))
		Expect(wantDeniedByPolicy(err, endpointSliceExportsVAPPolicyName, endpointSliceExportsDenialMessage)).To(Succeed())
	})

	It("should allow creating and updating an EndpointSliceExport in a member namespace", func() {
		export := newEndpointSliceExport(memberNamespace, fmt.Sprintf("export-%s", utils.RandStr()))
		Expect(hubUncachedClient.Create(ctx, export)).To(Succeed())

		export.SetLabels(map[string]string{"test": "updated"})
		Expect(hubUncachedClient.Update(ctx, export)).To(Succeed())
	})

	It("should use a fail-closed policy", func() {
		var policy admissionregistrationv1.ValidatingAdmissionPolicy
		Expect(hubUncachedClient.Get(ctx, types.NamespacedName{Name: endpointSliceExportsVAPPolicyName}, &policy)).To(Succeed())
		Expect(policy.Spec.FailurePolicy).ToNot(BeNil())
		Expect(*policy.Spec.FailurePolicy).To(Equal(admissionregistrationv1.Fail))
	})
})
