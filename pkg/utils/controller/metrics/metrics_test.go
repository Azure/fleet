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

package metrics

import (
	"testing"

	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

// TestControllerRuntimeMetricsAreSharedWithControllerRuntime verifies that the ControllerRuntime*
// collectors are the ones registered by controller-runtime rather than copies registered by fleet.
// controller-runtime enables native histograms on its reconcile time metric while the fleet
// definition does not, so a native histogram schema is only reported for controller-runtime's collector.
func TestControllerRuntimeMetricsAreSharedWithControllerRuntime(t *testing.T) {
	const controllerName = "test-shared-collector-controller"
	ControllerRuntimeReconcileTime.WithLabelValues(controllerName).Observe(0.1)

	mfs, err := metrics.Registry.Gather()
	if err != nil {
		t.Fatalf("Registry.Gather() = %v, want no error", err)
	}
	for _, mf := range mfs {
		if mf.GetName() != "controller_runtime_reconcile_time_seconds" {
			continue
		}
		for _, m := range mf.GetMetric() {
			for _, l := range m.GetLabel() {
				if l.GetName() == "controller" && l.GetValue() == controllerName {
					if m.GetHistogram().Schema == nil {
						t.Fatalf("controller_runtime_reconcile_time_seconds has no native histogram schema, want the collector registered by controller-runtime")
					}
					return
				}
			}
		}
	}
	t.Fatalf("controller_runtime_reconcile_time_seconds{controller=%q} not found in the registry", controllerName)
}
