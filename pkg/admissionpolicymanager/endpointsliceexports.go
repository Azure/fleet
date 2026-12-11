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
	admissionregistrationv1 "k8s.io/api/admissionregistration/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"

	placementv1beta1 "go.goms.io/fleet/apis/placement/v1beta1"
	"go.goms.io/fleet/pkg/utils/errors"
)

const (
	EndpointSliceExportsVAPGeneratorName = "DenyEndpointSliceExportsOutsideMemberNamespaces"
)

const (
	endpointSliceExportsVAPPolicyName        = "fleet-builtin-deny-endpointsliceexports-outside-member-namespaces"
	endpointSliceExportsVAPPolicyBindingName = "fleet-builtin-deny-endpointsliceexports-outside-member-namespaces-binding"
	endpointSliceExportsAPIGroup             = "networking.fleet.azure.com"
	endpointSliceExportsAPIVersion           = "v1alpha1"
	endpointSliceExportsResourceName         = "endpointsliceexports"
	endpointSliceExportsDenialMessage        = "creating or updating EndpointSliceExport resources outside fleet member namespaces is disallowed"
)

var _ ValidatingAdmissionPolicyGenerator = &EndpointSliceExportsValidatingAdmissionPolicyGenerator{}

// EndpointSliceExportsValidatingAdmissionPolicyGenerator constrains namespace placement; caller authorization
// within Fleet-owned member namespaces remains the responsibility of Kubernetes RBAC and existing guardrails.
type EndpointSliceExportsValidatingAdmissionPolicyGenerator struct {
	MemberNamespacePrefix string
}

// Name returns the name of the generator, which is used to determine if the generator is enabled.
func (g *EndpointSliceExportsValidatingAdmissionPolicyGenerator) Name() string {
	return EndpointSliceExportsVAPGeneratorName
}

// Validate validates the configuration of the generator.
func (g *EndpointSliceExportsValidatingAdmissionPolicyGenerator) Validate() error {
	if g.MemberNamespacePrefix == "" {
		return errors.NewUserError(nil, "member namespace prefix must be specified")
	}
	if !reservedNamespacePrefixRegexp.MatchString(g.MemberNamespacePrefix) {
		return errors.NewUserError(nil, "prefix contains illegal characters; only lowercase alphanumeric characters and hyphens are allowed", "prefix", g.MemberNamespacePrefix)
	}
	return nil
}

// PoliciesWithBindings generates a ValidatingAdmissionPolicy and its binding that deny EndpointSliceExport
// create and update requests outside Fleet-owned member namespaces.
//
// For simplicity, this method assumes that Validate has been called first.
func (g *EndpointSliceExportsValidatingAdmissionPolicyGenerator) PoliciesWithBindings() ([]PolicyWithBindings, error) {
	isInMemberNamespace, err := LogicalAnd(
		isInNamespaceWithPrefix(g.MemberNamespacePrefix),
		namespaceHasLabel(placementv1beta1.FleetResourceLabelKey, "true"),
	).Build()
	if err != nil {
		return nil, errors.Wraps(err, "failed to build CEL expression")
	}

	policy := &admissionregistrationv1.ValidatingAdmissionPolicy{
		ObjectMeta: metav1.ObjectMeta{
			Name: endpointSliceExportsVAPPolicyName,
		},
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
					Expression: isInMemberNamespace,
					Message:    endpointSliceExportsDenialMessage,
					Reason:     ptr.To(metav1.StatusReasonForbidden),
				},
			},
		},
	}

	binding := &admissionregistrationv1.ValidatingAdmissionPolicyBinding{
		ObjectMeta: metav1.ObjectMeta{
			Name: endpointSliceExportsVAPPolicyBindingName,
		},
		Spec: admissionregistrationv1.ValidatingAdmissionPolicyBindingSpec{
			PolicyName: endpointSliceExportsVAPPolicyName,
			ValidationActions: []admissionregistrationv1.ValidationAction{
				admissionregistrationv1.Deny,
			},
		},
	}

	return []PolicyWithBindings{
		{
			Policy:   policy,
			Bindings: []*admissionregistrationv1.ValidatingAdmissionPolicyBinding{binding},
		},
	}, nil
}
