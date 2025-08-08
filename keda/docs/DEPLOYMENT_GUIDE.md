# KEDA Zero Scaling Deployment Guide

## Overview

This guide provides comprehensive instructions for deploying the KEDA Zero Scaling MCP Server with Graceful Termination Webhook in production Kubernetes environments.

## Prerequisites

### System Requirements

- **Kubernetes**: v1.24+ (recommended: v1.29+)
- **Go**: v1.22+ (for building from source)
- **Helm**: v3.8+
- **kubectl**: Compatible with cluster version
- **cert-manager**: v1.12+ (recommended for TLS certificate management)

### Cluster Requirements

- **Minimum Resources**: 2 CPU cores, 4GB RAM available
- **Network Policy**: Allow webhooks on port 8443/tcp
- **Storage**: 1GB for logs and certificates
- **RBAC**: Cluster-admin permissions for initial setup

### Supported Platforms

- ✅ **AWS EKS** (1.24-1.30)
- ✅ **Azure AKS** (1.24-1.30)  
- ✅ **Google GKE** (1.24-1.30)
- ✅ **On-premises Kubernetes**
- ✅ **Kind/Minikube** (development only)

---

## Installation Methods

### Method 1: Helm Chart (Recommended)

#### Step 1: Add Helm Repository
```bash
# Add KEDA Helm repository
helm repo add kedacore https://kedacore.github.io/charts
helm repo update
```

#### Step 2: Install cert-manager (if not present)
```bash
# Install cert-manager for automatic TLS certificate management
kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.13.3/cert-manager.yaml

# Wait for cert-manager to be ready
kubectl wait --for=condition=ready pod -l app=cert-manager -n cert-manager --timeout=60s
```

#### Step 3: Create Namespace and Configuration
```bash
# Create namespace
kubectl create namespace keda-system

# Create configuration
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: ConfigMap
metadata:
  name: keda-mcp-config
  namespace: keda-system
data:
  config.yaml: |
    mcp:
      transport: stdio
      port: 3333
    keda:
      namespace: keda
      version:
        autoDetect: true
        core: "2.16.0"
        httpAddon: "0.9.0"
      scaling:
        defaultMinReplicas: 0
        defaultMaxReplicas: 10
        scaledownPeriod: 180
        targetConcurrency: 100
      httpAddon:
        enabled: true
        interceptor:
          minReplicas: 1
          maxReplicas: 50
    kubernetes:
      kubeconfig: ""
      context: ""
    webhook:
      enabled: true
      port: 8443
      certDir: "/etc/certs"
      tlsCertFile: "tls.crt"
      tlsPrivateKeyFile: "tls.key"
      webhookName: "graceful-termination-webhook"
      webhookNamespace: "keda-system"
      failurePolicy: "Fail"  # Use "Fail" in production
      gracefulTermination:
        terminationGracePeriodSeconds: 60
        preStopDelaySeconds: 30
        annotationKey: "skuber-plus.io/graceful-termination"
EOF
```

#### Step 4: Install KEDA Core Components
```bash
# Install KEDA core
helm upgrade --install keda kedacore/keda \
  --namespace keda \
  --create-namespace \
  --set prometheus.metricServer.enabled=true \
  --set prometheus.operator.enabled=true

# Verify KEDA installation
kubectl get pods -n keda
kubectl get scaledobjects,scaledjobs -A
```

#### Step 5: Install KEDA HTTP Add-on
```bash
# Install HTTP Add-on
helm upgrade --install http-add-on kedacore/keda-add-ons-http \
  --namespace keda \
  --set interceptor.replicas.min=1 \
  --set interceptor.replicas.max=50

# Verify HTTP Add-on
kubectl get pods -n keda -l app.kubernetes.io/name=keda-add-ons-http
```

### Method 2: Manual Deployment

#### Step 1: Build Server Binary
```bash
# Clone repository
git clone https://github.com/wondermove/keda-mcp-server.git
cd keda-mcp-server

# Build binary
GOWORK=off go build -o keda-webhook-server ./cmd/server

# Create container image
docker build -t your-registry/keda-mcp-server:v1.0.0 .
docker push your-registry/keda-mcp-server:v1.0.0
```

#### Step 2: Create RBAC Resources
```bash
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: ServiceAccount
metadata:
  name: keda-mcp-server
  namespace: keda-system
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: keda-mcp-server
rules:
- apiGroups: [""]
  resources: ["pods", "services", "endpoints", "configmaps"]
  verbs: ["get", "list", "watch", "create", "update", "patch"]
- apiGroups: ["apps"]
  resources: ["deployments", "replicasets"]
  verbs: ["get", "list", "watch", "update", "patch"]
- apiGroups: ["keda.sh"]
  resources: ["scaledobjects", "scaledjobs", "triggerauthentications"]
  verbs: ["*"]
- apiGroups: ["http.keda.sh"]
  resources: ["httpscaledobjects"]
  verbs: ["*"]
- apiGroups: ["admissionregistration.k8s.io"]
  resources: ["mutatingwebhookconfigurations"]
  verbs: ["get", "list", "watch", "create", "update", "patch"]
---
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRoleBinding
metadata:
  name: keda-mcp-server
roleRef:
  apiGroup: rbac.authorization.k8s.io
  kind: ClusterRole
  name: keda-mcp-server
subjects:
- kind: ServiceAccount
  name: keda-mcp-server
  namespace: keda-system
EOF
```

#### Step 3: Deploy Server
```bash
cat <<EOF | kubectl apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: keda-mcp-server
  namespace: keda-system
spec:
  replicas: 2
  selector:
    matchLabels:
      app: keda-mcp-server
  template:
    metadata:
      labels:
        app: keda-mcp-server
    spec:
      serviceAccountName: keda-mcp-server
      containers:
      - name: server
        image: your-registry/keda-mcp-server:v1.0.0
        ports:
        - containerPort: 8443
          name: webhook
          protocol: TCP
        env:
        - name: WEBHOOK_ENABLED
          value: "true"
        - name: WEBHOOK_CERT_DIR
          value: "/etc/certs"
        - name: KEDA_NAMESPACE
          value: "keda"
        volumeMounts:
        - name: webhook-certs
          mountPath: /etc/certs
          readOnly: true
        - name: config
          mountPath: /etc/config
          readOnly: true
        livenessProbe:
          httpGet:
            path: /healthz
            port: 8443
            scheme: HTTPS
          initialDelaySeconds: 30
          periodSeconds: 10
        readinessProbe:
          httpGet:
            path: /healthz
            port: 8443
            scheme: HTTPS
          initialDelaySeconds: 5
          periodSeconds: 5
        resources:
          requests:
            cpu: 100m
            memory: 128Mi
          limits:
            cpu: 500m
            memory: 256Mi
        securityContext:
          allowPrivilegeEscalation: false
          readOnlyRootFilesystem: true
          runAsNonRoot: true
          runAsUser: 65534
          capabilities:
            drop:
            - ALL
      volumes:
      - name: webhook-certs
        secret:
          secretName: webhook-server-certs
      - name: config
        configMap:
          name: keda-mcp-config
      securityContext:
        fsGroup: 65534
EOF
```

---

## TLS Certificate Setup

### Option 1: cert-manager (Recommended)

#### Create Certificate Issuer
```bash
cat <<EOF | kubectl apply -f -
apiVersion: cert-manager.io/v1
kind: ClusterIssuer
metadata:
  name: selfsigned-issuer
spec:
  selfSigned: {}
---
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
```

### Option 2: Manual Certificate Generation
```bash
#!/bin/bash
# Generate CA key and certificate
openssl genrsa -out ca.key 2048
openssl req -new -x509 -days 365 -key ca.key -out ca.crt -subj "/CN=keda-mcp-ca"

# Generate server key and certificate
openssl genrsa -out tls.key 2048
openssl req -new -key tls.key -out server.csr -subj "/CN=keda-mcp-server.keda-system.svc"

# Create certificate with SAN
cat > csr.conf <<EOF
[req]
req_extensions = v3_req
distinguished_name = req_distinguished_name
[req_distinguished_name]
[v3_req]
basicConstraints = CA:FALSE
keyUsage = nonRepudiation, digitalSignature, keyEncipherment
subjectAltName = @alt_names
[alt_names]
DNS.1 = keda-mcp-server.keda-system.svc
DNS.2 = keda-mcp-server.keda-system.svc.cluster.local
EOF

openssl x509 -req -in server.csr -CA ca.crt -CAkey ca.key -CAcreateserial -out tls.crt -days 365 -extensions v3_req -extfile csr.conf

# Create Kubernetes secret
kubectl create secret tls webhook-server-certs \
  --cert=tls.crt \
  --key=tls.key \
  -n keda-system

# Clean up
rm ca.key ca.crt server.csr csr.conf tls.crt tls.key
```

---

## Service Configuration

### Create Service
```bash
cat <<EOF | kubectl apply -f -
apiVersion: v1
kind: Service
metadata:
  name: keda-mcp-server
  namespace: keda-system
spec:
  selector:
    app: keda-mcp-server
  ports:
  - name: webhook
    port: 443
    targetPort: 8443
    protocol: TCP
  type: ClusterIP
EOF
```

### Create Mutating Webhook Configuration
```bash
# Get CA bundle from cert-manager certificate or manual setup
CA_BUNDLE=$(kubectl get secret webhook-server-certs -n keda-system -o jsonpath='{.data.ca\.crt}')

cat <<EOF | kubectl apply -f -
apiVersion: admissionregistration.k8s.io/v1
kind: MutatingAdmissionWebhook
metadata:
  name: graceful-termination-webhook
spec:
  clientConfig:
    service:
      name: keda-mcp-server
      namespace: keda-system
      path: /mutate
    caBundle: ${CA_BUNDLE}
  rules:
  - operations: ["CREATE", "UPDATE"]
    apiGroups: [""]
    apiVersions: ["v1"]
    resources: ["pods"]
  admissionReviewVersions: ["v1", "v1beta1"]
  sideEffects: None
  failurePolicy: Fail  # Use "Ignore" for testing
  namespaceSelector:
    matchLabels:
      keda-webhook: enabled
EOF
```

---

## Configuration Options

### Environment Variables

| Variable | Description | Default | Required |
|----------|-------------|---------|----------|
| `KEDA_MCP_CONFIG` | Config file path | `config.yaml` | No |
| `KEDA_NAMESPACE` | KEDA namespace | `keda` | No |
| `WEBHOOK_ENABLED` | Enable webhook | `false` | No |
| `WEBHOOK_CERT_DIR` | Certificate directory | `/etc/certs` | No |
| `WEBHOOK_NAMESPACE` | Webhook namespace | `keda-system` | No |
| `KUBECONFIG` | Kubernetes config | Auto-discover | No |
| `MCP_TRANSPORT` | Transport mode | `stdio` | No |

### Production Configuration Template

```yaml
# production-config.yaml
mcp:
  transport: stdio
  port: 3333

keda:
  namespace: keda
  version:
    autoDetect: true
    core: "2.16.0"
    httpAddon: "0.9.0"
  scaling:
    defaultMinReplicas: 0
    defaultMaxReplicas: 100
    scaledownPeriod: 300  # 5 minutes for production
    targetConcurrency: 100
  httpAddon:
    enabled: true
    interceptor:
      minReplicas: 2      # Higher minimum for HA
      maxReplicas: 100

kubernetes:
  kubeconfig: ""
  context: ""

webhook:
  enabled: true
  port: 8443
  certDir: "/etc/certs"
  tlsCertFile: "tls.crt"
  tlsPrivateKeyFile: "tls.key"
  webhookName: "graceful-termination-webhook"
  webhookNamespace: "keda-system"
  failurePolicy: "Fail"  # Strict policy for production
  gracefulTermination:
    terminationGracePeriodSeconds: 120  # Longer grace period
    preStopDelaySeconds: 60            # More time for cleanup
    annotationKey: "skuber-plus.io/graceful-termination"
```

---

## Health Checks & Monitoring

### Liveness and Readiness Probes
```yaml
livenessProbe:
  httpGet:
    path: /healthz
    port: 8443
    scheme: HTTPS
  initialDelaySeconds: 30
  periodSeconds: 10
  timeoutSeconds: 5
  failureThreshold: 3

readinessProbe:
  httpGet:
    path: /healthz
    port: 8443
    scheme: HTTPS
  initialDelaySeconds: 5
  periodSeconds: 5
  timeoutSeconds: 3
  failureThreshold: 3
```

### Monitoring Setup
```bash
# Create ServiceMonitor for Prometheus
cat <<EOF | kubectl apply -f -
apiVersion: monitoring.coreos.com/v1
kind: ServiceMonitor
metadata:
  name: keda-mcp-server
  namespace: keda-system
spec:
  selector:
    matchLabels:
      app: keda-mcp-server
  endpoints:
  - port: webhook
    path: /metrics
    scheme: https
    tlsConfig:
      insecureSkipVerify: true
EOF
```

---

## Network Policies

### Secure Network Configuration
```bash
cat <<EOF | kubectl apply -f -
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: keda-mcp-server-netpol
  namespace: keda-system
spec:
  podSelector:
    matchLabels:
      app: keda-mcp-server
  policyTypes:
  - Ingress
  - Egress
  ingress:
  - from:
    - namespaceSelector:
        matchLabels:
          name: kube-system  # Allow from API server
    ports:
    - protocol: TCP
      port: 8443
  egress:
  - to: []  # Allow all egress for Kubernetes API access
    ports:
    - protocol: TCP
      port: 443
    - protocol: TCP
      port: 6443
  - to: []  # Allow DNS
    ports:
    - protocol: UDP
      port: 53
EOF
```

---

## Post-Deployment Verification

### Step 1: Verify KEDA Components
```bash
# Check KEDA pods
kubectl get pods -n keda
kubectl get scaledobjects,scaledjobs -A

# Check KEDA HTTP Add-on
kubectl get pods -n keda -l app.kubernetes.io/name=keda-add-ons-http
```

### Step 2: Verify Webhook Server
```bash
# Check webhook deployment
kubectl get deployment keda-mcp-server -n keda-system
kubectl get pods -n keda-system -l app=keda-mcp-server

# Check webhook service
kubectl get service keda-mcp-server -n keda-system

# Check webhook configuration
kubectl get mutatingwebhookconfiguration graceful-termination-webhook
```

### Step 3: Test Webhook Functionality
```bash
# Create test namespace with webhook enabled
kubectl create namespace webhook-test
kubectl label namespace webhook-test keda-webhook=enabled

# Deploy test application
cat <<EOF | kubectl apply -f -
apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-app
  namespace: webhook-test
spec:
  replicas: 1
  selector:
    matchLabels:
      app: test-app
  template:
    metadata:
      labels:
        app: test-app
        scaling-type: zero-scaling
      annotations:
        skuber-plus.io/graceful-termination: "enabled"
    spec:
      containers:
      - name: nginx
        image: nginx:latest
        ports:
        - containerPort: 80
EOF

# Check if webhook mutated the pod
kubectl get pod -n webhook-test -o yaml | grep -A 5 -B 5 "terminationGracePeriodSeconds"
```

### Step 4: Test Zero Scaling
```bash
# Apply zero scaling via MCP (requires MCP client)
echo '{"method":"tools/call","params":{"name":"keda_apply","arguments":{"namespace":"webhook-test","deployment":"test-app","minReplicas":0,"maxReplicas":5}}}' | ./keda-webhook-server

# Check ScaledObject creation
kubectl get scaledobject -n webhook-test

# Check HTTPScaledObject creation
kubectl get httpscaledobject -n webhook-test
```

---

## Production Deployment Checklist

### Pre-Deployment
- [ ] Kubernetes cluster meets minimum requirements
- [ ] cert-manager installed and configured
- [ ] RBAC permissions reviewed and applied
- [ ] Network policies configured
- [ ] Resource quotas set appropriately
- [ ] Backup strategy defined

### Deployment
- [ ] KEDA core components installed
- [ ] KEDA HTTP Add-on installed
- [ ] TLS certificates generated and deployed
- [ ] Webhook server deployed with HA configuration
- [ ] Service and webhook configuration applied
- [ ] Health checks configured
- [ ] Monitoring and alerting setup

### Post-Deployment
- [ ] All pods running and healthy
- [ ] Webhook connectivity tested
- [ ] Zero scaling functionality verified
- [ ] Graceful termination tested
- [ ] Performance benchmarks completed
- [ ] Documentation updated
- [ ] Operations team trained

### Security
- [ ] Network policies applied
- [ ] RBAC permissions minimized
- [ ] TLS certificates valid and expiring alerts configured
- [ ] Container security scanning passed
- [ ] Admission controller security reviewed

---

## Troubleshooting

For common issues and solutions, see [TROUBLESHOOTING_GUIDE.md](./TROUBLESHOOTING_GUIDE.md).

For architecture details, see [ARCHITECTURE.md](./ARCHITECTURE.md).