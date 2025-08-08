# KEDA Zero Scaling Test - Deployment Commands

## 🚀 Quick Deployment (3 Steps)

### Step 1: Setup Nodes
```bash
cd zero-scaling-test
./scripts/setup-nodes.sh --auto
```

### Step 2: Deploy All Pods
```bash
./scripts/deploy-all.sh
```

### Step 3: Test Traffic Patterns
```bash
./scripts/traffic-test.sh comprehensive
```

---

## 📋 Individual Commands

### Node Management
```bash
# Auto-distribute node labels
./scripts/setup-nodes.sh --auto

# Manual node selection
./scripts/setup-nodes.sh --manual

# Show current status
./scripts/setup-nodes.sh --show

# Validate setup
./scripts/setup-nodes.sh --validate
```

### Deployment Options
```bash
# Deploy all (combined manifest)
./scripts/deploy-all.sh

# Deploy individual manifests
./scripts/deploy-all.sh --individual

# Dry run
./scripts/deploy-all.sh --dry-run

# Deploy to specific namespace
./scripts/deploy-all.sh --namespace keda-test

# Validate existing deployment
./scripts/deploy-all.sh --validate-only

# Test connectivity
./scripts/deploy-all.sh --test

# Cleanup everything
./scripts/deploy-all.sh --cleanup
```

### Traffic Testing
```bash
# Comprehensive test (all patterns)
./scripts/traffic-test.sh comprehensive

# Chain scaling test (Pod C → Pod D)
./scripts/traffic-test.sh pattern1

# Independent scaling test (Pod E)
./scripts/traffic-test.sh pattern2

# Persistent baseline test (Pod A, B)
./scripts/traffic-test.sh baseline

# Monitor scaling behavior
./scripts/traffic-test.sh monitor

# High-intensity test (60 RPS, 10 concurrent)
./scripts/traffic-test.sh -r 60 -c 10 -d 180

# Custom namespace
NAMESPACE=keda-test ./scripts/traffic-test.sh
```

---

## 🔍 Verification Commands

### Check Deployment Status
```bash
kubectl get deployments -o wide
kubectl get pods -o wide
kubectl get services -o wide
```

### Verify Zero Scaling Configuration
```bash
# Should show 0 replicas for zero-app-c, zero-app-d, zero-app-e
kubectl get deployments | grep zero-app

# Check persistent apps (should be 1 replica)
kubectl get deployments | grep persistent-app
```

### Test Service Endpoints
```bash
# Pod A (Persistent)
kubectl run test --image=curlimages/curl --rm -it -- curl http://persistent-app-a-service:8080

# Pod B (Persistent)  
kubectl run test --image=curlimages/curl --rm -it -- curl http://persistent-app-b-service:8081/status/200

# Pod C (Zero - will trigger scaling)
kubectl run test --image=curlimages/curl --rm -it -- curl http://zero-app-c-service:8082/health

# Pod D (Zero - will trigger scaling)
kubectl run test --image=curlimages/curl --rm -it -- curl http://zero-app-d-service:8083/status/200

# Pod E (Zero - will trigger scaling)
kubectl run test --image=curlimages/curl --rm -it -- curl http://zero-app-e-service:8084/health
```

### Monitor Scaling Events
```bash
# Watch deployments scale
kubectl get deployments -w

# View scaling events
kubectl get events --sort-by='.firstTimestamp' | grep -i scale

# Monitor resource usage
kubectl top pods

# Check node placement
kubectl get pods -o wide --sort-by='{.spec.nodeName}'
```

---

## ⚡ One-Line Deployment

```bash
cd zero-scaling-test && ./scripts/setup-nodes.sh --auto && ./scripts/deploy-all.sh && ./scripts/traffic-test.sh comprehensive
```

---

## 📊 Expected Results

After successful deployment:

| Component | Expected Status |
|-----------|-----------------|
| **persistent-app-a** | 1/1 Ready (tier=standard) |
| **persistent-app-b** | 1/1 Ready (tier=performance) |
| **zero-app-c** | 0/0 Ready → scales on traffic |
| **zero-app-d** | 0/0 Ready → scales when C calls it |
| **zero-app-e** | 0/0 Ready → scales independently |

### Service Endpoints
- `persistent-app-a-service:8080` ✅ Always available
- `persistent-app-b-service:8081` ✅ Always available  
- `zero-app-c-service:8082` ⚡ Scales from 0 on traffic
- `zero-app-d-service:8083` ⚡ Scales when called by C
- `zero-app-e-service:8084` ⚡ Scales independently

---

## 🚨 Troubleshooting

### If pods are Pending:
```bash
# Check node labels
kubectl get nodes --show-labels | grep tier

# Fix with auto-labeling
./scripts/setup-nodes.sh --auto
```

### If services are unreachable:
```bash
# Check service endpoints
kubectl get endpoints

# Verify pod readiness
kubectl get pods
```

### If scaling doesn't work:
```bash
# Verify zero replicas
kubectl get deployments | grep "0/0"

# Test manual scaling
kubectl scale deployment zero-app-c --replicas=1
```