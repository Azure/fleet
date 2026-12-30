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
	"errors"

	"github.com/prometheus/client_golang/prometheus"
	// Imported for its side effect: it guarantees that controller-runtime registers its own controller
	// metrics (in an internal package) before the init function below runs, so that the
	// ControllerRuntime* collectors resolve to the exact collectors controller-runtime uses.
	_ "sigs.k8s.io/controller-runtime/pkg/controller"
	"sigs.k8s.io/controller-runtime/pkg/metrics"
)

var (
	// FleetReconcileTotal is a prometheus counter metrics which holds the total
	// number of reconciliations per controller. It has two labels. controller label refers
	// to the controller name and result label refers to the reconcile result i.e
	// success, error, requeue, requeue_after.
	FleetReconcileTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fleet_workload_reconcile_total",
		Help: "Total number of reconciliations per controller",
	}, []string{"controller", "result"})

	// FleetReconcileErrors is a prometheus counter metrics which holds the total
	// number of errors from the Reconciler.
	FleetReconcileErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "fleet_workload_reconcile_errors_total",
		Help: "Total number of reconciliation errors per controller",
	}, []string{"controller"})

	// FleetReconcileTime is a prometheus metric which keeps track of the duration
	// of reconciliations.
	FleetReconcileTime = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "fleet_workload_reconcile_time_seconds",
		Help: "Length of time per reconciliation per controller",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.15, 0.2, 0.25, 0.3, 0.35, 0.4, 0.45, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0,
			1.25, 1.5, 1.75, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5, 6, 7, 8, 9, 10, 15, 20, 25, 30, 40, 50, 60},
	}, []string{"controller"})

	// FleetWorkerCount is a prometheus metric which holds the number of
	// concurrent reconciles per controller.
	FleetWorkerCount = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fleet_workload_max_concurrent_reconciles",
		Help: "Maximum number of concurrent reconciles per controller",
	}, []string{"controller"})

	// FleetActiveWorkers is a prometheus metric which holds the number
	// of active workers per controller.
	FleetActiveWorkers = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "fleet_workload_active_workers",
		Help: "Number of currently used workers per controller",
	}, []string{"controller"})
)

// The ControllerRuntime* metrics below are the standard controller-runtime controller metrics.
// Fleet controllers that run on their own work queue (see pkg/utils/controller) report to them in
// addition to the fleet_workload_* metrics, so that they show up next to every other
// controller-runtime based controller. The names, help strings, and labels must stay identical to
// the ones in sigs.k8s.io/controller-runtime/pkg/internal/controller/metrics; registering an
// identical collector returns the one already registered by controller-runtime.
var (
	// ControllerRuntimeReconcileTotal is controller-runtime's controller_runtime_reconcile_total metric.
	ControllerRuntimeReconcileTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "controller_runtime_reconcile_total",
		Help: "Total number of reconciliations per controller",
	}, []string{"controller", "result"})

	// ControllerRuntimeReconcileErrors is controller-runtime's controller_runtime_reconcile_errors_total metric.
	ControllerRuntimeReconcileErrors = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "controller_runtime_reconcile_errors_total",
		Help: "Total number of reconciliation errors per controller",
	}, []string{"controller"})

	// ControllerRuntimeReconcileTime is controller-runtime's controller_runtime_reconcile_time_seconds metric.
	ControllerRuntimeReconcileTime = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name: "controller_runtime_reconcile_time_seconds",
		Help: "Length of time per reconciliation per controller",
		Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.15, 0.2, 0.25, 0.3, 0.35, 0.4, 0.45, 0.5, 0.6, 0.7, 0.8, 0.9, 1.0,
			1.25, 1.5, 1.75, 2.0, 2.5, 3.0, 3.5, 4.0, 4.5, 5, 6, 7, 8, 9, 10, 15, 20, 25, 30, 40, 50, 60},
	}, []string{"controller"})

	// ControllerRuntimeWorkerCount is controller-runtime's controller_runtime_max_concurrent_reconciles metric.
	ControllerRuntimeWorkerCount = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "controller_runtime_max_concurrent_reconciles",
		Help: "Maximum number of concurrent reconciles per controller",
	}, []string{"controller"})

	// ControllerRuntimeActiveWorkers is controller-runtime's controller_runtime_active_workers metric.
	ControllerRuntimeActiveWorkers = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "controller_runtime_active_workers",
		Help: "Number of currently used workers per controller",
	}, []string{"controller"})
)

func init() {
	metrics.Registry.MustRegister(
		FleetReconcileTotal,
		FleetReconcileErrors,
		FleetReconcileTime,
		FleetWorkerCount,
		FleetActiveWorkers,
	)

	ControllerRuntimeReconcileTotal = registerOrGetExisting(ControllerRuntimeReconcileTotal)
	ControllerRuntimeReconcileErrors = registerOrGetExisting(ControllerRuntimeReconcileErrors)
	ControllerRuntimeReconcileTime = registerOrGetExisting(ControllerRuntimeReconcileTime)
	ControllerRuntimeWorkerCount = registerOrGetExisting(ControllerRuntimeWorkerCount)
	ControllerRuntimeActiveWorkers = registerOrGetExisting(ControllerRuntimeActiveWorkers)
}

// registerOrGetExisting registers the collector with the controller-runtime registry, or returns
// the identical collector that has already been registered. It panics on any other registration
// error (e.g. the help string or labels drifted from controller-runtime's definition).
func registerOrGetExisting[T prometheus.Collector](c T) T {
	err := metrics.Registry.Register(c)
	if err == nil {
		return c
	}
	var are prometheus.AlreadyRegisteredError
	if errors.As(err, &are) {
		if existing, ok := are.ExistingCollector.(T); ok {
			return existing
		}
	}
	panic(err)
}
