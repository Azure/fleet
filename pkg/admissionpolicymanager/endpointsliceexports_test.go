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

	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"

	"go.goms.io/fleet/pkg/utils"
)

func TestEndpointSliceExportsPoliciesWithBindings(t *testing.T) {
	generator := &EndpointSliceExportsValidatingAdmissionPolicyGenerator{
		MemberNamespacePrefix: utils.FleetMemberNamespacePrefix,
	}
	if err := generator.Validate(); err != nil {
		t.Fatalf("Validate() = %v, want no error", err)
	}

	policiesWithBindings, err := generator.PoliciesWithBindings()
	if err != nil {
		t.Fatalf("PoliciesWithBindings() = %v, want no error", err)
	}
	if len(policiesWithBindings) != 1 {
		t.Fatalf("PoliciesWithBindings() returned %d policies, want 1", len(policiesWithBindings))
	}

	policyWithBindings := policiesWithBindings[0]
	policy := policyWithBindings.Policy
	if policy.Name != endpointSliceExportsVAPPolicyName {
		t.Errorf("policy name = %q, want %q", policy.Name, endpointSliceExportsVAPPolicyName)
	}
	if policy.Spec.FailurePolicy == nil || *policy.Spec.FailurePolicy != admissionregistrationv1.Fail {
		t.Errorf("failure policy = %v, want Fail", policy.Spec.FailurePolicy)
	}
	if policy.Spec.MatchConstraints == nil || len(policy.Spec.MatchConstraints.ResourceRules) != 1 {
		t.Fatalf("resource rules = %v, want exactly one", policy.Spec.MatchConstraints)
	}

	rule := policy.Spec.MatchConstraints.ResourceRules[0].RuleWithOperations
	if len(rule.Operations) != 2 || rule.Operations[0] != admissionregistrationv1.Create || rule.Operations[1] != admissionregistrationv1.Update {
		t.Errorf("operations = %v, want [CREATE UPDATE]", rule.Operations)
	}
	if len(rule.APIGroups) != 1 || rule.APIGroups[0] != endpointSliceExportsAPIGroup {
		t.Errorf("API groups = %v, want [%s]", rule.APIGroups, endpointSliceExportsAPIGroup)
	}
	if len(rule.APIVersions) != 1 || rule.APIVersions[0] != endpointSliceExportsAPIVersion {
		t.Errorf("API versions = %v, want [%s]", rule.APIVersions, endpointSliceExportsAPIVersion)
	}
	if len(rule.Resources) != 1 || rule.Resources[0] != endpointSliceExportsResourceName {
		t.Errorf("resources = %v, want [%s]", rule.Resources, endpointSliceExportsResourceName)
	}

	if len(policy.Spec.Validations) != 1 {
		t.Fatalf("validations = %v, want exactly one", policy.Spec.Validations)
	}
	wantExpression := `request.namespace.startsWith("fleet-member-") && has(namespaceObject.metadata.labels) && "kubernetes-fleet.io/is-fleet-resource" in namespaceObject.metadata.labels && namespaceObject.metadata.labels["kubernetes-fleet.io/is-fleet-resource"] == "true"`
	if policy.Spec.Validations[0].Expression != wantExpression {
		t.Errorf("validation expression = %q, want %q", policy.Spec.Validations[0].Expression, wantExpression)
	}
	if policy.Spec.Validations[0].Message != endpointSliceExportsDenialMessage {
		t.Errorf("validation message = %q, want %q", policy.Spec.Validations[0].Message, endpointSliceExportsDenialMessage)
	}

	if len(policyWithBindings.Bindings) != 1 {
		t.Fatalf("bindings = %d, want 1", len(policyWithBindings.Bindings))
	}
	binding := policyWithBindings.Bindings[0]
	if binding.Spec.PolicyName != endpointSliceExportsVAPPolicyName {
		t.Errorf("binding policy name = %q, want %q", binding.Spec.PolicyName, endpointSliceExportsVAPPolicyName)
	}
	if len(binding.Spec.ValidationActions) != 1 || binding.Spec.ValidationActions[0] != admissionregistrationv1.Deny {
		t.Errorf("validation actions = %v, want [Deny]", binding.Spec.ValidationActions)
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
