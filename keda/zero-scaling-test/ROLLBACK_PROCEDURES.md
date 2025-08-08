# KEDA Environment Rollback Procedures

## 🎯 Emergency Rollback Guide

### 🚨 When to Execute Rollback:
- KEDA installation fails or causes cluster issues
- Test applications interfere with existing services
- Performance degradation detected
- Resource conflicts or quota exceeded
- User request to restore clean environment

## 📋 Rollback Sequence (Execute in Order)

### Phase 1: Test Applications Cleanup
```bash
# 1. Remove test deployments
kubectl delete deployment persistent-app-a persistent-app-b -n default
kubectl delete deployment zero-app-c zero-app-d zero-app-e -n default

# 2. Remove test services
kubectl delete service persistent-app-a-service persistent-app-b-service -n default  
kubectl delete service zero-app-c-service zero-app-d-service zero-app-e-service -n default

# 3. Remove test configmaps and secrets
kubectl delete configmap --selector=app.kubernetes.io/component=keda-test -n default
kubectl delete secret --selector=app.kubernetes.io/component=keda-test -n default

# 4. Verify cleanup
kubectl get all -n default | grep -E "(persistent-app|zero-app)"
```

### Phase 2: HTTPScaledObjects Cleanup
```bash
# 1. List and remove HTTPScaledObjects
kubectl get httpscaledobjects --all-namespaces
kubectl delete httpscaledobjects --all --all-namespaces

# 2. List and remove ScaledObjects
kubectl get scaledobjects --all-namespaces  
kubectl delete scaledobjects --all --all-namespaces

# 3. Verify CRD resources cleanup
kubectl get httpscaledobjects,scaledobjects --all-namespaces
```

### Phase 3: KEDA HTTP Add-on Removal
```bash
# 1. Uninstall HTTP Add-on
helm uninstall keda-http-addon -n keda-system

# 2. Wait for pod termination
kubectl wait --for=delete pod --selector=app.kubernetes.io/name=keda-add-ons-http \
  -n keda-system --timeout=120s

# 3. Verify removal
kubectl get pods -n keda-system | grep -i http
```

### Phase 4: KEDA Core Removal
```bash
# 1. Uninstall KEDA Core
helm uninstall keda -n keda-system

# 2. Wait for operator termination  
kubectl wait --for=delete pod --selector=app=keda-operator \
  -n keda-system --timeout=180s

# 3. Force delete stuck resources (if needed)
kubectl patch scaledobjects.keda.sh --all --type='merge' -p='{"metadata":{"finalizers":[]}}' --all-namespaces
kubectl patch httpscaledobjects.http.keda.sh --all --type='merge' -p='{"metadata":{"finalizers":[]}}' --all-namespaces
```

### Phase 5: CRD and Namespace Cleanup
```bash
# 1. Remove KEDA CRDs (CAUTION: This removes all ScaledObjects)
kubectl delete crd scaledobjects.keda.sh
kubectl delete crd scaledjobs.keda.sh  
kubectl delete crd triggerauthentications.keda.sh
kubectl delete crd httpscaledobjects.http.keda.sh

# 2. Delete keda-system namespace
kubectl delete namespace keda-system --timeout=300s

# 3. Force delete namespace if stuck
kubectl patch namespace keda-system -p='{"spec":{"finalizers":[]}}' --type=merge
kubectl delete namespace keda-system --force --grace-period=0
```

### Phase 6: Node Labels Cleanup
```bash
# 1. Remove tier labels from all nodes
kubectl label nodes --all tier-

# 2. Verify label removal
kubectl get nodes --show-labels | grep tier || echo "All tier labels removed"

# 3. Remove other test-related labels
kubectl label nodes --all keda-test-
kubectl label nodes --all zero-scaling-test-
```

### Phase 7: Final Verification
```bash
# 1. Verify clean state
echo "=== ROLLBACK VERIFICATION ==="
echo "1. KEDA CRDs:"
kubectl get crd | grep keda || echo "   ✅ No KEDA CRDs"

echo "2. KEDA Namespaces:"  
kubectl get ns | grep keda || echo "   ✅ No KEDA namespaces"

echo "3. KEDA Resources:"
kubectl get all --all-namespaces | grep keda || echo "   ✅ No KEDA resources"

echo "4. Test Applications:"
kubectl get all -n default | grep -E "(test|zero-app|persistent-app)" || echo "   ✅ No test apps"

echo "5. Node Labels:"
kubectl get nodes --show-labels | grep tier || echo "   ✅ No tier labels"

echo "6. Cluster Health:"
kubectl get componentstatuses
```

## ⚡ Quick Rollback Script
```bash
#!/bin/bash
# quick-rollback.sh - Emergency rollback execution

echo "🚨 EXECUTING EMERGENCY KEDA ROLLBACK"
echo "This will remove ALL KEDA resources and test applications"
read -p "Continue? (y/N): " -n 1 -r
echo
if [[ $REPLY =~ ^[Yy]$ ]]; then
    # Execute all rollback phases
    kubectl delete httpscaledobjects,scaledobjects --all --all-namespaces --timeout=60s
    helm uninstall keda-http-addon keda -n keda-system --timeout=180s
    kubectl delete namespace keda-system --force --grace-period=0
    kubectl delete crd scaledobjects.keda.sh scaledjobs.keda.sh triggerauthentications.keda.sh httpscaledobjects.http.keda.sh
    kubectl label nodes --all tier- keda-test- zero-scaling-test-
    kubectl delete deployment,service --selector=app.kubernetes.io/component=keda-test -n default
    echo "✅ ROLLBACK COMPLETED"
else
    echo "❌ ROLLBACK CANCELLED"
fi
```

## 🔄 State Restoration Points

### Backup Data Location:
- **Cluster Config**: `/Users/tw.kim/.kube/remote-clusters/master-config`
- **Original Namespace List**: 9 namespaces (see KEDA_PREREQUISITES_CHECKLIST.md)
- **Node Configuration**: No tier labels, all nodes Ready
- **Existing Services**: observability stack, metallb-system intact

### Pre-Rollback Verification:
```bash
# Create snapshot before rollback
kubectl get all --all-namespaces > pre-rollback-snapshot.yaml
kubectl get crd > pre-rollback-crds.yaml
kubectl get nodes --show-labels > pre-rollback-nodes.yaml
```

### Post-Rollback Validation:
1. **Cluster Health**: All nodes Ready, components healthy
2. **Existing Services**: observability stack unchanged  
3. **Network**: SSH tunnel maintained
4. **Storage**: No PV/PVC orphaned
5. **Performance**: Resource usage back to baseline

## 📞 Emergency Contacts & Resources
- **SSH Tunnel**: localhost:6443 → 192.168.254.220:6443
- **Cluster Access**: /Users/tw.kim/.kube/remote-clusters/master-config
- **Backup Location**: zero-scaling-test/ directory
- **Logs**: kubectl logs -n keda-system (during rollback)

---
**⚠️ IMPORTANT**: Always verify observability namespace integrity after rollback  
**📝 Last Updated**: 2025년 8월 8일 금요일 06:12:38 KST