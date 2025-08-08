# KIND Cluster Node Selector Guide for KEDA Testing

## Node Configuration Overview

### Current Cluster Setup
- **Cluster Name**: `keda-test-multinode`
- **Total Nodes**: 3 (1 control-plane + 2 worker nodes)
- **Kubernetes Version**: v1.32.2

### Node Labels

#### Control Plane Node
- **Name**: `keda-test-multinode-control-plane`
- **Labels**: `node-type=control-plane`
- **Role**: Kubernetes control plane operations

#### Worker Node 1 (Standard Tier)
- **Name**: `keda-test-multinode-worker`
- **Labels**: 
  - `tier=standard`
  - `node-type=worker`
  - `performance=low`
- **Purpose**: Simulate minimal resource environment for basic workloads

#### Worker Node 2 (Performance Tier)
- **Name**: `keda-test-multinode-worker2`
- **Labels**:
  - `tier=performance`
  - `node-type=worker` 
  - `performance=high`
- **Purpose**: Simulate high-performance environment for intensive workloads

## Node Selector Examples

### Deploy to Standard Tier
```yaml
spec:
  template:
    spec:
      nodeSelector:
        tier: standard
```

### Deploy to Performance Tier
```yaml
spec:
  template:
    spec:
      nodeSelector:
        tier: performance
```

### Deploy to Any Worker Node
```yaml
spec:
  template:
    spec:
      nodeSelector:
        node-type: worker
```

### Deploy by Performance Level
```yaml
# Low performance workloads
spec:
  template:
    spec:
      nodeSelector:
        performance: low

# High performance workloads
spec:
  template:
    spec:
      nodeSelector:
        performance: high
```

## KEDA Testing Scenarios

### Scenario 1: Resource-Based Scaling
Deploy applications with different resource requirements to test how KEDA handles scaling on different node tiers.

### Scenario 2: Queue-Based Zero Scaling
Test KEDA's ability to scale from zero on both node types using different message queue scalers.

### Scenario 3: Performance Comparison
Compare scaling performance and response times between standard and performance tier nodes.

## Useful Commands

```bash
# Check node labels
kubectl get nodes --show-labels

# View nodes by tier
kubectl get nodes -l tier=standard
kubectl get nodes -l tier=performance

# Monitor pod placement
kubectl get pods -o wide

# Describe node resources
kubectl describe nodes | grep -E "(Name:|Allocatable:|Allocated resources:)"
```

## Quick Setup Commands

```bash
# Switch to cluster context
kubectl config use-context kind-keda-test-multinode

# Verify cluster is ready
kubectl get nodes

# Install KEDA
kubectl apply -f https://github.com/kedacore/keda/releases/download/v2.12.1/keda-2.12.1.yaml

# Wait for KEDA to be ready
kubectl wait --for=condition=Available deployment/keda-operator -n keda-system --timeout=300s
```