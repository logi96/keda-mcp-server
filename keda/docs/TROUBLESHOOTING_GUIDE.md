# KEDA Zero Scaling Troubleshooting Guide

## Overview

This guide provides solutions for common issues encountered when deploying and operating the KEDA Zero Scaling MCP Server with Graceful Termination Webhook.

---

## Quick Diagnostic Commands

### System Health Check
```bash
# Quick health check script
#!/bin/bash
echo "=== KEDA Zero Scaling System Health Check ==="

echo "1. Checking KEDA components..."
kubectl get pods -n keda --no-headers | grep -v Running && echo "❌ KEDA pods not running" || echo "✅ KEDA pods healthy"

echo "2. Checking webhook server..."
kubectl get pods -n keda-system -l app=keda-mcp-server --no-headers | grep -v Running && echo "❌ Webhook server not running" || echo "✅ Webhook server healthy"

echo "3. Checking webhook configuration..."
kubectl get mutatingwebhookconfiguration graceful-termination-webhook >/dev/null 2>&1 && echo "✅ Webhook configured" || echo "❌ Webhook not configured"

echo "4. Checking certificates..."
kubectl get secret webhook-server-certs -n keda-system >/dev/null 2>&1 && echo "✅ Certificates present" || echo "❌ Certificates missing"

echo "5. Checking ScaledObjects..."
SCALED_OBJECTS=$(kubectl get scaledobjects -A --no-headers | wc -l)
echo "📊 Active ScaledObjects: $SCALED_OBJECTS"
```

### Log Collection
```bash
# Collect logs for troubleshooting
kubectl logs -n keda deployment/keda-operator --tail=100 > keda-operator.log
kubectl logs -n keda deployment/keda-metrics-apiserver --tail=100 > keda-metrics.log
kubectl logs -n keda deployment/keda-admission-webhooks --tail=100 > keda-admission.log
kubectl logs -n keda deployment/keda-add-ons-http-operator --tail=100 > http-addon.log
kubectl logs -n keda-system deployment/keda-mcp-server --tail=100 > webhook-server.log
```

---

## Common Issues & Solutions

### 1. KEDA Installation Issues

#### Issue: KEDA Operator Not Starting
**Symptoms:**
- KEDA operator pod in CrashLoopBackOff
- Error: `failed to create client: failed to get server resources`

**Diagnosis:**
```bash
kubectl describe pod -n keda -l app.kubernetes.io/name=keda-operator
kubectl logs -n keda deployment/keda-operator
```

**Solutions:**
1. **RBAC Issues:**
```bash
# Verify RBAC permissions
kubectl auth can-i create scaledobjects --as=system:serviceaccount:keda:keda-operator
kubectl get clusterrole keda-operator -o yaml

# Fix common RBAC issue
kubectl patch clusterrole keda-operator --type='merge' -p='{"rules":[{"apiGroups":[""],"resources":["events"],"verbs":["create","patch"]}]}'
```

2. **API Server Version:**
```bash
# Check Kubernetes version compatibility
kubectl version --short
# KEDA 2.16.0 requires Kubernetes 1.24+

# Update KEDA if needed
helm upgrade keda kedacore/keda --namespace keda --version 2.16.0
```

3. **Resource Constraints:**
```bash
# Check node resources
kubectl top nodes
kubectl describe node

# Increase resource limits
helm upgrade keda kedacore/keda --namespace keda \
  --set operator.resources.requests.memory=128Mi \
  --set operator.resources.limits.memory=256Mi
```

#### Issue: HTTP Add-on Installation Failed
**Symptoms:**
- HTTP add-on operator not starting
- Error: `failed to install CRDs`

**Solutions:**
```bash
# Manually install CRDs first
kubectl apply -f https://github.com/kedacore/http-add-on/releases/download/v0.9.0/keda-http-add-on-0.9.0-crds.yaml

# Then install the add-on
helm upgrade --install http-add-on kedacore/keda-add-ons-http --namespace keda

# Verify CRDs
kubectl get crd | grep http.keda.sh
```

### 2. Webhook Server Issues

#### Issue: Webhook Server Not Starting
**Symptoms:**
- Webhook server pod in CrashLoopBackOff
- Error: `failed to read TLS certificate`

**Diagnosis:**
```bash
kubectl describe pod -n keda-system -l app=keda-mcp-server
kubectl logs -n keda-system deployment/keda-mcp-server
```

**Solutions:**
1. **Certificate Issues:**
```bash
# Check certificate secret
kubectl get secret webhook-server-certs -n keda-system -o yaml

# Regenerate certificates using cert-manager
kubectl delete certificate webhook-server-certs -n keda-system
cat <<EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: webhook-server-certs
  namespace: keda-system
spec:
  secretName: webhook-server-certs
  dnsNames:
  - keda-mcp-server.keda-system.svc
  - keda-mcp-server.keda-system.svc.cluster.local
  issuerRef:
    name: selfsigned-issuer
    kind: ClusterIssuer
EOF

# Wait for certificate generation
kubectl wait --for=condition=ready certificate webhook-server-certs -n keda-system --timeout=60s
```

2. **Port Binding Issues:**
```bash
# Check if port 8443 is already in use
kubectl get pods -n keda-system -o wide
netstat -tlnp | grep 8443

# Change webhook port if needed
kubectl set env deployment/keda-mcp-server -n keda-system WEBHOOK_PORT=9443
kubectl patch service keda-mcp-server -n keda-system -p '{"spec":{"ports":[{"port":443,"targetPort":9443}]}}'
```

#### Issue: Webhook Not Mutating Pods
**Symptoms:**
- Pods created without graceful termination settings
- No webhook events in logs

**Diagnosis:**
```bash
# Check webhook configuration
kubectl get mutatingwebhookconfiguration graceful-termination-webhook -o yaml

# Test webhook connectivity
kubectl run test-pod --image=nginx --dry-run=server -o yaml

# Check namespace labels
kubectl get namespace webhook-test -o yaml | grep labels -A 5
```

**Solutions:**
1. **Namespace Selector:**
```bash
# Ensure namespace has required label
kubectl label namespace your-namespace keda-webhook=enabled

# Or remove namespace selector for global application
kubectl patch mutatingwebhookconfiguration graceful-termination-webhook --type='merge' -p='{"webhooks":[{"name":"graceful-termination.keda.sh","namespaceSelector":null}]}'
```

2. **Webhook Rules:**
```bash
# Update webhook rules to include all required resources
cat <<EOF | kubectl apply -f -
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingAdmissionWebhook
metadata:
  name: graceful-termination-webhook
spec:
  webhooks:
  - name: graceful-termination.keda.sh
    clientConfig:
      service:
        name: keda-mcp-server
        namespace: keda-system
        path: /mutate
    rules:
    - operations: ["CREATE"]
      apiGroups: [""]
      apiVersions: ["v1"] 
      resources: ["pods"]
    admissionReviewVersions: ["v1", "v1beta1"]
    sideEffects: None
    failurePolicy: Ignore
EOF
```

### 3. Zero Scaling Issues

#### Issue: Deployment Not Scaling to Zero
**Symptoms:**
- ScaledObject created but replicas remain at minimum
- No scaling events in KEDA operator logs

**Diagnosis:**
```bash
# Check ScaledObject status
kubectl describe scaledobject your-app -n your-namespace

# Check HPA status
kubectl get hpa -n your-namespace

# Check KEDA operator logs
kubectl logs -n keda deployment/keda-operator | grep your-app
```

**Solutions:**
1. **HTTP Add-on Not Ready:**
```bash
# Check HTTP interceptor
kubectl get pods -n keda -l app.kubernetes.io/name=keda-add-ons-http-interceptor

# Scale up interceptor if needed
kubectl scale deployment keda-add-ons-http-interceptor --replicas=2 -n keda

# Check HTTPScaledObject
kubectl describe httpscaledobject your-app -n your-namespace
```

2. **Incorrect Scaler Configuration:**
```bash
# Fix common HTTP scaler issues
cat <<EOF | kubectl apply -f -
apiVersion: keda.sh/v1alpha1
kind: ScaledObject
metadata:
  name: your-app
  namespace: your-namespace
spec:
  scaleTargetRef:
    name: your-app
  minReplicas: 0
  maxReplicas: 10
  cooldownPeriod: 60
  triggers:
  - type: http
    metadata:
      host: your-app.your-namespace.svc.cluster.local
      targetPendingRequests: "5"
      scaleToZeroOnInvalidCredentials: "true"
EOF
```

#### Issue: Slow Scale-Up from Zero
**Symptoms:**
- Long delay when scaling from 0 to 1 replica
- Cold start taking more than expected

**Solutions:**
1. **Optimize Interceptor:**
```bash
# Increase interceptor resources
helm upgrade http-add-on kedacore/keda-add-ons-http --namespace keda \
  --set interceptor.resources.requests.cpu=200m \
  --set interceptor.resources.requests.memory=256Mi \
  --set interceptor.replicas.min=2 \
  --set interceptor.replicas.max=10
```

2. **Reduce Cooldown Period:**
```bash
kubectl patch scaledobject your-app -n your-namespace --type='merge' -p='{"spec":{"cooldownPeriod":30}}'
```

### 4. Graceful Termination Issues

#### Issue: Pods Not Terminating Gracefully
**Symptoms:**
- Pods killed abruptly during scale-down
- Connection errors during termination

**Diagnosis:**
```bash
# Check pod termination events
kubectl get events -n your-namespace --sort-by='.lastTimestamp' | grep Killing

# Check preStop hook execution
kubectl logs your-pod -n your-namespace -c your-container --previous
```

**Solutions:**
1. **Increase Grace Period:**
```bash
# Update webhook configuration
kubectl patch configmap keda-mcp-config -n keda-system --type='merge' -p='{"data":{"config.yaml":"webhook:\n  gracefulTermination:\n    terminationGracePeriodSeconds: 120\n    preStopDelaySeconds: 60"}}'

# Restart webhook server
kubectl rollout restart deployment keda-mcp-server -n keda-system
```

2. **Fix PreStop Hook:**
```bash
# Check if preStop hook is added correctly
kubectl get pod your-pod -n your-namespace -o yaml | grep -A 10 preStop

# Manually add preStop hook if webhook isn't working
kubectl patch deployment your-app -n your-namespace --type='merge' -p='{"spec":{"template":{"spec":{"containers":[{"name":"your-container","lifecycle":{"preStop":{"exec":{"command":["/bin/sh","-c","nginx -s quit; sleep 30"]}}}}]}}}}'
```

### 5. Performance Issues

#### Issue: High CPU Usage in KEDA Components
**Symptoms:**
- KEDA operator consuming excessive CPU
- Frequent reconciliation cycles

**Solutions:**
```bash
# Increase resource limits
helm upgrade keda kedacore/keda --namespace keda \
  --set operator.resources.limits.cpu=1000m \
  --set operator.resources.limits.memory=512Mi \
  --set metricsServer.resources.limits.cpu=500m \
  --set metricsServer.resources.limits.memory=256Mi

# Reduce reconciliation frequency
kubectl patch scaledobject your-app -n your-namespace --type='merge' -p='{"spec":{"pollingInterval":60}}'
```

#### Issue: Memory Leaks in Webhook Server
**Symptoms:**
- Webhook server memory usage continuously increasing
- OOMKilled events

**Solutions:**
```bash
# Increase memory limits
kubectl patch deployment keda-mcp-server -n keda-system --type='merge' -p='{"spec":{"template":{"spec":{"containers":[{"name":"server","resources":{"limits":{"memory":"512Mi"}}}]}}}}'

# Enable memory profiling
kubectl set env deployment/keda-mcp-server -n keda-system GODEBUG=gctrace=1

# Restart webhook server regularly (temporary fix)
kubectl annotate deployment keda-mcp-server -n keda-system deployment.kubernetes.io/restartedAt-
```

---

## Debugging Tools & Scripts

### 1. Webhook Test Script
```bash
#!/bin/bash
# webhook-test.sh - Test webhook functionality

NAMESPACE=${1:-webhook-test}
kubectl create namespace $NAMESPACE --dry-run=client -o yaml | kubectl apply -f -
kubectl label namespace $NAMESPACE keda-webhook=enabled --overwrite

cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: Pod
metadata:
  name: webhook-test-pod
  namespace: $NAMESPACE
  labels:
    scaling-type: zero-scaling
  annotations:
    skuber-plus.io/graceful-termination: "enabled"
spec:
  containers:
  - name: nginx
    image: nginx:alpine
    ports:
    - containerPort: 80
EOF

echo "Testing webhook mutation..."
kubectl get pod webhook-test-pod -n $NAMESPACE -o yaml | grep -A 5 -B 5 "terminationGracePeriodSeconds\|preStop"

kubectl delete pod webhook-test-pod -n $NAMESPACE
kubectl delete namespace $NAMESPACE
```

### 2. Zero Scaling Test Script
```bash
#!/bin/bash
# zero-scaling-test.sh - Test zero scaling functionality

NAMESPACE=${1:-scaling-test}
APP_NAME=${2:-test-app}

kubectl create namespace $NAMESPACE --dry-run=client -o yaml | kubectl apply -f -

# Deploy test application
cat <<EOF | kubectl apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: $APP_NAME
  namespace: $NAMESPACE
spec:
  replicas: 1
  selector:
    matchLabels:
      app: $APP_NAME
  template:
    metadata:
      labels:
        app: $APP_NAME
    spec:
      containers:
      - name: web
        image: nginx:alpine
        ports:
        - containerPort: 80
---
apiVersion: v1
kind: Service
metadata:
  name: $APP_NAME
  namespace: $NAMESPACE
spec:
  selector:
    app: $APP_NAME
  ports:
  - port: 80
    targetPort: 80
EOF

# Create ScaledObject
cat <<EOF | kubectl apply -f -
apiVersion: keda.sh/v1alpha1
kind: ScaledObject
metadata:
  name: $APP_NAME
  namespace: $NAMESPACE
spec:
  scaleTargetRef:
    name: $APP_NAME
  minReplicas: 0
  maxReplicas: 5
  triggers:
  - type: http
    metadata:
      host: $APP_NAME.$NAMESPACE.svc.cluster.local
      targetPendingRequests: "1"
EOF

echo "Waiting for scaling to zero..."
sleep 60
kubectl get deployment $APP_NAME -n $NAMESPACE

echo "Testing scale up with HTTP request..."
kubectl run curl-test --image=curlimages/curl:latest --rm -it --restart=Never -- \
  curl -H "Host: $APP_NAME.$NAMESPACE.svc.cluster.local" http://keda-add-ons-http-interceptor.keda.svc.cluster.local/

sleep 30
kubectl get deployment $APP_NAME -n $NAMESPACE

# Cleanup
kubectl delete namespace $NAMESPACE
```

### 3. Certificate Validation Script
```bash
#!/bin/bash
# cert-validation.sh - Validate webhook certificates

NAMESPACE=${1:-keda-system}
SECRET_NAME=${2:-webhook-server-certs}

echo "Checking certificate secret..."
kubectl get secret $SECRET_NAME -n $NAMESPACE >/dev/null 2>&1 || { echo "❌ Certificate secret not found"; exit 1; }

echo "Extracting certificate..."
kubectl get secret $SECRET_NAME -n $NAMESPACE -o jsonpath='{.data.tls\.crt}' | base64 -d > /tmp/webhook.crt

echo "Certificate information:"
openssl x509 -in /tmp/webhook.crt -text -noout | grep -A 2 -B 2 "Subject:\|Validity\|DNS:"

echo "Certificate expiry:"
openssl x509 -in /tmp/webhook.crt -enddate -noout

echo "Validating certificate against service..."
EXPECTED_DNS="keda-mcp-server.$NAMESPACE.svc"
if openssl x509 -in /tmp/webhook.crt -text -noout | grep -q $EXPECTED_DNS; then
    echo "✅ Certificate contains expected DNS name"
else
    echo "❌ Certificate missing expected DNS name: $EXPECTED_DNS"
fi

rm /tmp/webhook.crt
```

---

## Monitoring & Alerting

### Essential Metrics to Monitor

1. **KEDA Components Health:**
   - `keda_operator_ready`
   - `keda_metrics_server_ready`
   - `keda_http_addon_ready`

2. **Scaling Metrics:**
   - `keda_scaledobject_current_replicas`
   - `keda_scaledobject_scaling_events_total`
   - `keda_http_pending_requests`

3. **Webhook Metrics:**
   - `webhook_requests_total`
   - `webhook_mutations_total`
   - `webhook_response_time_seconds`

### Alerting Rules
```yaml
groups:
- name: keda-zero-scaling
  rules:
  - alert: KEDAOperatorDown
    expr: up{job="keda-operator"} == 0
    for: 1m
    labels:
      severity: critical
    annotations:
      summary: "KEDA operator is down"
      
  - alert: WebhookServerDown
    expr: up{job="keda-mcp-server"} == 0
    for: 30s
    labels:
      severity: critical
    annotations:
      summary: "Webhook server is down"
      
  - alert: CertificateExpiringSoon
    expr: (webhook_certificate_expiry_timestamp - time()) / 86400 < 7
    for: 1m
    labels:
      severity: warning
    annotations:
      summary: "Webhook certificate expires in less than 7 days"
      
  - alert: HighWebhookLatency
    expr: histogram_quantile(0.95, webhook_response_time_seconds) > 1
    for: 5m
    labels:
      severity: warning
    annotations:
      summary: "High webhook response latency"
```

---

## Getting Help

### Log Collection for Support
```bash
#!/bin/bash
# collect-logs.sh - Collect logs for support

TIMESTAMP=$(date +%Y%m%d-%H%M%S)
LOGDIR="keda-logs-$TIMESTAMP"
mkdir -p $LOGDIR

echo "Collecting KEDA logs..."
kubectl logs -n keda deployment/keda-operator --tail=500 > $LOGDIR/keda-operator.log
kubectl logs -n keda deployment/keda-metrics-apiserver --tail=500 > $LOGDIR/keda-metrics.log
kubectl logs -n keda deployment/keda-add-ons-http-operator --tail=500 > $LOGDIR/http-addon-operator.log
kubectl logs -n keda deployment/keda-add-ons-http-interceptor --tail=500 > $LOGDIR/http-interceptor.log

echo "Collecting webhook server logs..."
kubectl logs -n keda-system deployment/keda-mcp-server --tail=500 > $LOGDIR/webhook-server.log

echo "Collecting system information..."
kubectl version > $LOGDIR/cluster-version.txt
kubectl get nodes -o wide > $LOGDIR/nodes.txt
kubectl get pods -A > $LOGDIR/all-pods.txt
kubectl get scaledobjects -A > $LOGDIR/scaledobjects.txt
kubectl get httpscaledobjects -A > $LOGDIR/httpscaledobjects.txt

echo "Collecting configurations..."
kubectl get configmap keda-mcp-config -n keda-system -o yaml > $LOGDIR/webhook-config.yaml
kubectl get mutatingwebhookconfiguration graceful-termination-webhook -o yaml > $LOGDIR/webhook-registration.yaml

echo "Creating archive..."
tar -czf $LOGDIR.tar.gz $LOGDIR
rm -rf $LOGDIR

echo "Logs collected in $LOGDIR.tar.gz"
echo "Please attach this file when requesting support"
```

### Community Resources
- **GitHub Issues**: https://github.com/wondermove/keda-mcp-server/issues
- **KEDA Community**: https://github.com/kedacore/keda/discussions
- **Kubernetes Slack**: #keda channel

### Professional Support
For enterprise support and consulting services, contact the development team through the official channels listed in the project documentation.