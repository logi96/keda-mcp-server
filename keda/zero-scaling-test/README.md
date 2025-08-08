# KEDA Zero Scaling Test Environment

Comprehensive Kubernetes deployment manifests and testing scripts for KEDA Zero Scaling validation with 5 specialized test pods.

## 🎯 Pod Configuration Overview

| Pod | Name | Type | Node Tier | Port | Purpose | Scaling Behavior |
|-----|------|------|-----------|------|---------|------------------|
| **A** | persistent-app-a | Persistent | standard | 8080 | Baseline workload | Always 1 replica |
| **B** | persistent-app-b | Persistent | performance | 8081 | Baseline workload | Always 1 replica |
| **C** | zero-app-c | Zero Scaling | standard | 8082 | Traffic1 Entry | 0→N (calls Pod D) |
| **D** | zero-app-d | Zero Scaling | performance | 8083 | Traffic1 Chain | 0→N (called by C) |
| **E** | zero-app-e | Zero Scaling | performance | 8084 | Traffic2 Independent | 0→N (standalone) |

## 🏗️ Architecture

```
Traffic Pattern 1 (Chain Scaling):
External → Pod C (entry) → Pod D (chain)
         8082              8083

Traffic Pattern 2 (Independent):
External → Pod E (standalone)
         8084

Persistent Baseline:
Pod A (8080) + Pod B (8081) - Always running
```

## 📁 Directory Structure

```
zero-scaling-test/
├── manifests/
│   ├── pod-a-persistent.yaml              # Pod A: nginx, tier=standard
│   ├── pod-b-persistent.yaml              # Pod B: httpbin, tier=performance
│   ├── pod-c-zero-traffic1-entry.yaml     # Pod C: nginx+curl, calls Pod D
│   ├── pod-d-zero-traffic1-chain.yaml     # Pod D: httpbin, called by C
│   ├── pod-e-zero-traffic2-independent.yaml # Pod E: nginx, standalone
│   └── all-pods-combined.yaml             # Combined deployment
└── scripts/
    ├── setup-nodes.sh                     # Node labeling utility
    ├── deploy-all.sh                      # Deployment orchestrator
    └── traffic-test.sh                    # Traffic generation & testing
```

## 🚀 Quick Start

### 1. Prepare Cluster Nodes

```bash
# Automatic node labeling (recommended)
./scripts/setup-nodes.sh --auto

# Manual node selection
./scripts/setup-nodes.sh --manual

# Validate node setup
./scripts/setup-nodes.sh --validate
```

### 2. Deploy All Pods

```bash
# Deploy using combined manifest (fast)
./scripts/deploy-all.sh

# Deploy individual manifests (detailed)
./scripts/deploy-all.sh --individual

# Dry run deployment
./scripts/deploy-all.sh --dry-run

# Deploy to specific namespace
./scripts/deploy-all.sh --namespace keda-test
```

### 3. Generate Traffic & Test Scaling

```bash
# Comprehensive test (all patterns)
./scripts/traffic-test.sh comprehensive

# Test chain scaling only (C → D)
./scripts/traffic-test.sh pattern1

# Test independent scaling (E)
./scripts/traffic-test.sh pattern2

# Monitor scaling behavior
./scripts/traffic-test.sh monitor
```

## 🎛️ Advanced Usage

### Deployment Options

```bash
# Validate existing deployment
./scripts/deploy-all.sh --validate-only

# Test connectivity after deployment
./scripts/deploy-all.sh --test

# Cleanup all resources
./scripts/deploy-all.sh --cleanup
```

### Traffic Testing Options

```bash
# High-intensity traffic (60 RPS, 10 concurrent users)
./scripts/traffic-test.sh -r 60 -c 10 -d 180

# Monitor scaling for 5 minutes
./scripts/traffic-test.sh monitor -d 300

# Test specific namespace
NAMESPACE=keda-test ./scripts/traffic-test.sh
```

### Node Management

```bash
# Show current node status
./scripts/setup-nodes.sh --show

# Remove all tier labels
./scripts/setup-nodes.sh --remove

# List available nodes
./scripts/setup-nodes.sh --list
```

## 🔧 Resource Specifications

### Pod A - Persistent Standard (nginx)
```yaml
resources:
  requests: { cpu: 50m, memory: 64Mi }
  limits: { cpu: 100m, memory: 128Mi }
nodeSelector: { tier: standard }
replicas: 1 (persistent)
```

### Pod B - Persistent Performance (httpbin)
```yaml
resources:
  requests: { cpu: 100m, memory: 128Mi }
  limits: { cpu: 200m, memory: 256Mi }
nodeSelector: { tier: performance }
replicas: 1 (persistent)
```

### Pod C - Zero Scaling Entry (nginx+curl)
```yaml
resources:
  requests: { cpu: 20m, memory: 32Mi }
  limits: { cpu: 50m, memory: 64Mi }
nodeSelector: { tier: standard }
replicas: 0 (zero scaling)
capabilities: [internal-calls-to-pod-d]
```

### Pod D - Zero Scaling Chain (httpbin)
```yaml
resources:
  requests: { cpu: 30m, memory: 48Mi }
  limits: { cpu: 100m, memory: 96Mi }
nodeSelector: { tier: performance }
replicas: 0 (zero scaling)
role: traffic1-chain-endpoint
```

### Pod E - Zero Scaling Independent (nginx)
```yaml
resources:
  requests: { cpu: 20m, memory: 32Mi }
  limits: { cpu: 50m, memory: 64Mi }
nodeSelector: { tier: performance }
replicas: 0 (zero scaling)
role: traffic2-independent
```

## 🎯 KEDA Integration Points

### ScaledObject Targets

```yaml
# Pod C (Traffic1 Entry)
scaleTargetRef:
  name: zero-app-c
minReplicaCount: 0
maxReplicaCount: 5

# Pod D (Traffic1 Chain) 
scaleTargetRef:
  name: zero-app-d
minReplicaCount: 0  
maxReplicaCount: 3

# Pod E (Traffic2 Independent)
scaleTargetRef:
  name: zero-app-e
minReplicaCount: 0
maxReplicaCount: 4
```

### Traffic Endpoints for KEDA HTTP Add-on

- **Pod C**: `http://zero-app-c-service.default.svc.cluster.local:8082`
- **Pod D**: `http://zero-app-d-service.default.svc.cluster.local:8083`
- **Pod E**: `http://zero-app-e-service.default.svc.cluster.local:8084`

## 📊 Testing Scenarios

### 1. Chain Scaling Validation
- Generate traffic to Pod C endpoint
- Verify Pod C scales from 0→1
- Generate internal traffic C→D
- Verify Pod D scales from 0→1
- Validate chain reaction timing

### 2. Independent Scaling Validation  
- Generate traffic to Pod E endpoint
- Verify Pod E scales independently
- Confirm no impact on other pods
- Test parallel scaling with Traffic1

### 3. Persistent Baseline Validation
- Maintain constant load on Pod A & B
- Verify persistent pods remain stable
- Confirm resource isolation
- Validate node placement

## 🔍 Monitoring & Debugging

### Real-time Monitoring
```bash
# Watch deployment status
kubectl get deployments -w

# Monitor pod scaling events
kubectl get events --sort-by='.firstTimestamp'

# Check resource utilization
kubectl top pods

# View pod logs
kubectl logs -f deployment/zero-app-c
```

### Health Check Endpoints
- **Pod A**: `http://persistent-app-a-service:8080/`
- **Pod B**: `http://persistent-app-b-service:8081/status/200`
- **Pod C**: `http://zero-app-c-service:8082/health`
- **Pod D**: `http://zero-app-d-service:8083/status/200`
- **Pod E**: `http://zero-app-e-service:8084/health`

## 🚨 Troubleshooting

### Common Issues

1. **Pods Stuck in Pending**
   ```bash
   # Check node labels
   kubectl get nodes --show-labels | grep tier
   # Fix: Run setup-nodes.sh --auto
   ```

2. **Zero Scaling Not Working**
   ```bash
   # Verify replica count
   kubectl get deployments
   # Should show 0 replicas for zero-app-c, zero-app-d, zero-app-e
   ```

3. **Traffic Generation Fails**
   ```bash
   # Check service endpoints
   kubectl get services
   # Test connectivity from test pod
   kubectl run test --image=curlimages/curl --rm -it -- curl http://service:port
   ```

4. **Node Placement Issues**
   ```bash
   # Verify node selectors
   kubectl describe pod <pod-name> | grep "Node-Selectors"
   # Check node capacity
   kubectl describe node <node-name>
   ```

## 📈 Success Criteria

- ✅ **Persistent Pods**: Always maintain 1 replica
- ✅ **Zero Scaling**: Start with 0 replicas, scale on traffic  
- ✅ **Node Placement**: Correct tier assignment
- ✅ **Chain Reaction**: Pod C traffic triggers Pod D scaling
- ✅ **Independence**: Pod E scales without affecting others
- ✅ **Resource Limits**: All pods respect CPU/memory constraints
- ✅ **Fast Startup**: Zero scaling pods ready within 5 seconds

## 🔄 Cleanup

```bash
# Remove all test deployments
./scripts/deploy-all.sh --cleanup

# Remove node labels
./scripts/setup-nodes.sh --remove

# Delete namespace (if custom)
kubectl delete namespace keda-test
```

---

**🎯 Goal**: Validate KEDA Zero Scaling with comprehensive traffic patterns and resource isolation
**📊 Metric**: All 5 pods deployable with correct scaling behavior and node placement
**✅ Success**: Zero-downtime scaling with proper resource utilization and traffic routing