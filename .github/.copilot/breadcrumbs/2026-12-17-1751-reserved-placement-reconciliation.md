# Reserved placement reconciliation

- Approved plan: reject reserved-namespace placement inputs before controller side effects, clean up Works
  generated from reserved-namespace bindings, and restrict member placement permissions to Work operations.

The hub-agent-managed member Role now grants only Work permissions in the placement API group.
The placement controller, scheduler, and rollout controller ignore placements in reserved namespaces.
The work generator never generates Work for a binding in a reserved namespace. It deletes Works whose parent
labels point to such a binding, searching all namespaces instead of trusting `spec.targetCluster`, and then
reports a `WorkSynchronized=False` condition or releases the finalizer of a deleting binding. This is safe because
no legitimate placement is reconciled in a reserved namespace.

`make reviewable`, the focused regression tests, and the placement, rollout, scheduler, member-cluster, and utility
suites passed.
