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
	"testing"

	"github.com/google/go-cmp/cmp"
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	"go.goms.io/fleet/pkg/utils"
)

func TestEndpointSliceExportsPoliciesWithBindings(t *testing.T) {
	generator := &EndpointSliceExportsValidatingAdmissionPolicyGenerator{
		MemberNamespacePrefix: utils.FleetMemberNamespacePrefix,
	}
	if err := generator.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want no error", err)
	}

	got, err := generator.PoliciesWithBindings()
	if err != nil {
		t.Fatalf("PoliciesWithBindings() = %v, want no error", err)
	}

	want := []PolicyWithBindings{
		{
			Policy: &admissionregistrationv1.ValidatingAdmissionPolicy{
				ObjectMeta: metav1.ObjectMeta{Name: endpointSliceExportsVAPPolicyName},
				Spec: admissionregistrationv1.ValidatingAdmissionPolicySpec{
					FailurePolicy: ptr.To(admissionregistrationv1.Fail),
					MatchConstraints: &admissionregistrationv1.MatchResources{
						ResourceRules: []admissionregistrationv1.NamedRuleWithOperations{
							{
								RuleWithOperations: admissionregistrationv1.RuleWithOperations{
									Operations: []admissionregistrationv1.OperationType{
										admissionregistrationv1.Create,
										admissionregistrationv1.Update,
									},
									Rule: admissionregistrationv1.Rule{
										APIGroups:   []string{endpointSliceExportsAPIGroup},
										APIVersions: []string{endpointSliceExportsAPIVersion},
										Resources:   []string{endpointSliceExportsResourceName},
									},
								},
							},
						},
					},
					Validations: []admissionregistrationv1.Validation{
						{
							Expression: `(request.namespace.startsWith("fleet-member-")) && (has(namespaceObject.metadata.labels) && "kubernetes-fleet.io/is-fleet-resource" in namespaceObject.metadata.labels && namespaceObject.metadata.labels["kubernetes-fleet.io/is-fleet-resource"] == "true")`,
							Message:    endpointSliceExportsDenialMessage,
							Reason:     ptr.To(metav1.StatusReasonForbidden),
						},
					},
				},
			},
			Bindings: []*admissionregistrationv1.ValidatingAdmissionPolicyBinding{
				{
					ObjectMeta: metav1.ObjectMeta{Name: endpointSliceExportsVAPPolicyBindingName},
					Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{
						PolicyName: endpointSliceExportsVAPPolicyName,
						ValidationActions: []admissionregistrationv1.ValidationAction{
							admissionregistrationv1.Deny,
						},
					},
				},
			},
		},
	}

	if diff := cmp.Diff(got, want); diff != "" {
		t.Errorf("PoliciesWithBindings() mismatch (-got, +want):\n%s", diff)
	}
}

func TestEndpointSliceExportsValidate(t *testing.T) {
	testCases := map[string]struct {
		prefix  string
		wantErr bool
	}{
		"valid member prefix": {prefix: utils.FleetMemberNamespacePrefix},
		"empty prefix":        {wantErr: true},
		"invalid prefix":      {prefix: `fleet-member-"`, wantErr: true},
	}

	for name, testCase := range testCases {
		t.Run(name, func(t *testing.T) {
			generator := &EndpointSliceExportsValidatingAdmissionPolicyGenerator{MemberNamespacePrefix: testCase.prefix}
			err := generator.Validate()
			if testCase.wantErr && err == nil {
				t.Fatal("Validate() = nil, want error")
			}
			if !testCase.wantErr && err != nil {
				t.Fatalf("Validate() = %v, want no error", err)
			}
		})
	}
}
