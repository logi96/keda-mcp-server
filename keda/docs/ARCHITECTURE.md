# KEDA Zero Scaling Architecture Documentation

## System Overview

The KEDA Zero Scaling system combines Kubernetes Event-driven Autoscaling (KEDA) with graceful pod termination capabilities through a mutating admission webhook. This architecture enables applications to scale to zero replicas during idle periods while ensuring graceful handling of in-flight requests during scale-down operations.

## Architecture Diagram

```mermaid
graph TB
    subgraph "Kubernetes Cluster"
        subgraph "keda Namespace" 
            KO[KEDA Operator]
            KMS[KEDA Metrics Server]
            KHA[KEDA HTTP Add-on Operator]
            KHI[KEDA HTTP Interceptor]
        end
        
        subgraph "keda-system Namespace"
            MCP[MCP Server]
            WH[Webhook Server]
            CM[ConfigMap]
            SEC[TLS Secrets]
        end
        
        subgraph "Application Namespace"
            APP[Application Pod]
            SVC[Service]
            SO[ScaledObject]
            HSO[HTTPScaledObject]
        end
        
        subgraph "Kubernetes API"
            API[API Server]
            ADM[Admission Controllers]
        end
    end
    
    subgraph "External"
        CLIENT[HTTP Client]
        MCP_CLIENT[MCP Client]
    end
    
    %% Data Flow
    CLIENT -->|HTTP Requests| KHI
    KHI -->|Route Traffic| SVC
    SVC -->|Load Balance| APP
    
    MCP_CLIENT -->|MCP Protocol| MCP
    MCP -->|Manage KEDA| KO
    MCP -->|Apply ScaledObjects| SO
    
    KO -->|Monitor Triggers| SO
    KO -->|Scale Deployment| APP
    KHI -->|Report Metrics| KMS
    KMS -->|Provide Metrics| SO
    
    API -->|Pod Creation| ADM
    ADM -->|Mutate Request| WH
    WH -->|Inject Grace Settings| APP
    
    %% Configuration
    CM -.->|Config| MCP
    CM -.->|Config| WH
    SEC -.->|TLS Certs| WH
```

## Core Components

### 1. KEDA Core Components

#### KEDA Operator
- **Purpose**: Main controller for KEDA resources
- **Responsibilities**:
  - Manages ScaledObject and ScaledJob resources
  - Creates and manages Horizontal Pod Autoscalers (HPA)
  - Monitors scaling triggers and metrics
  - Handles scale-to-zero and scale-from-zero operations

- **Resources**:
  - CPU: 100m request, 1000m limit
  - Memory: 128Mi request, 1Gi limit
  - Replicas: 1 (can be scaled for HA)

#### KEDA Metrics Server
- **Purpose**: Exposes external metrics to Kubernetes HPA
- **Responsibilities**:
  - Collects metrics from scalers
  - Provides metrics API endpoint for HPA
  - Caches metric values for performance

- **Resources**:
  - CPU: 100m request, 1000m limit
  - Memory: 128Mi request, 1Gi limit

#### KEDA HTTP Add-on Components

##### HTTP Add-on Operator
- **Purpose**: Manages HTTP scaling resources
- **Responsibilities**:
  - Creates and manages HTTPScaledObjects
  - Configures HTTP interceptor routing
  - Manages HTTP traffic routing rules

##### HTTP Interceptor
- **Purpose**: Intercepts and routes HTTP traffic for zero scaling
- **Responsibilities**:
  - Receives HTTP requests for scaled-to-zero applications
  - Triggers scale-up operations
  - Queues requests during scale-up
  - Routes traffic to application pods when ready

- **Scaling Configuration**:
  - Min Replicas: 1-2 (for high availability)
  - Max Replicas: 10-50 (based on load)
  - Auto-scaling based on pending requests

### 2. MCP Server Components

#### MCP Server Core
- **Purpose**: Model Context Protocol interface for KEDA operations
- **Transport**: stdio (default) or HTTP
- **Capabilities**:
  - Tool execution (keda_install, keda_apply, keda_status, webhook_validate)
  - Configuration management
  - Integration with webhook validator

```go
type MCPServer struct {
    kedaManager      *keda.Manager
    webhookValidator *webhook.Validator
    config           *config.Config
    logger           *log.Logger
}
```

#### Available MCP Tools

1. **keda_install**: Installs KEDA core and HTTP add-on
2. **keda_apply**: Creates ScaledObject for zero scaling
3. **keda_status**: Checks KEDA component health
4. **webhook_validate**: Validates webhook configuration

### 3. Webhook Server Components

#### Mutating Admission Webhook
- **Purpose**: Injects graceful termination settings into pods
- **Endpoint**: `/mutate` on port 8443 (HTTPS)
- **Security**: TLS with mutual authentication

**Webhook Flow:**
```mermaid
sequenceDiagram
    participant K8s as Kubernetes API
    participant WH as Webhook Server
    participant POD as Pod
    
    K8s->>WH: AdmissionReview (Pod Creation)
    WH->>WH: Check Annotation/Labels
    WH->>WH: Generate JSON Patches
    WH->>K8s: AdmissionReview Response
    K8s->>POD: Create Pod with Patches Applied
```

#### Graceful Termination Logic
- **Target Criteria**:
  - Annotation: `skuber-plus.io/graceful-termination: "enabled"`
  - Label: `scaling-type: "zero-scaling"`
  - KEDA-managed pods: `keda.sh/http-scaling-enabled`

- **Injected Settings**:
  ```yaml
  spec:
    terminationGracePeriodSeconds: 60
    containers:
    - lifecycle:
        preStop:
          exec:
            command: ["/bin/sh", "-c", "nginx -s quit; sleep 30"]
  ```

## Scaling Architecture

### Zero Scaling Flow

#### Scale Down to Zero
```mermaid
sequenceDiagram
    participant HPA as HPA Controller
    participant KO as KEDA Operator
    participant APP as Application
    participant WH as Webhook
    
    HPA->>KO: No HTTP requests detected
    KO->>APP: Scale to 0 replicas
    APP->>WH: Pod termination signal
    WH->>APP: Execute preStop hook
    APP->>APP: Graceful shutdown (60s)
    APP->>KO: Pod terminated
```

#### Scale Up from Zero  
```mermaid
sequenceDiagram
    participant CLIENT as HTTP Client
    participant INT as HTTP Interceptor
    participant KO as KEDA Operator
    participant APP as Application
    
    CLIENT->>INT: HTTP Request
    INT->>INT: Queue request
    INT->>KO: Signal scale-up needed
    KO->>APP: Scale to 1 replica
    APP->>APP: Pod startup
    APP->>INT: Ready signal
    INT->>APP: Forward queued request
    APP->>CLIENT: HTTP Response
```

### Scaling Triggers

#### HTTP Scaler Configuration
```yaml
triggers:
- type: http
  metadata:
    host: app.namespace.svc.cluster.local
    targetPendingRequests: "1"
    scaleToZeroOnInvalidCredentials: "true"
    granularity: "1s"
```

#### Scaling Parameters
- **minReplicas**: 0 (enables zero scaling)
- **maxReplicas**: Configurable (default: 10)
- **targetConcurrency**: Requests per replica (default: 100)
- **cooldownPeriod**: Scale-down delay (default: 180s)

## Security Architecture

### TLS Certificate Management

#### Certificate Requirements
- **Algorithm**: RSA 2048-bit or ECDSA P-256
- **Subject**: CN=keda-mcp-server.keda-system.svc
- **SAN**: 
  - keda-mcp-server.keda-system.svc
  - keda-mcp-server.keda-system.svc.cluster.local
- **Usage**: Digital Signature, Key Encipherment

#### Certificate Sources
1. **cert-manager** (Recommended):
   ```yaml
   apiVersion: cert-manager.io/v1
   kind: Certificate
   metadata:
     name: webhook-server-certs
   spec:
     secretName: webhook-server-certs
     dnsNames:
     - keda-mcp-server.keda-system.svc
     - keda-mcp-server.keda-system.svc.cluster.local
   ```

2. **Manual Generation**:
   - Self-signed for development
   - CA-signed for production

### RBAC Configuration

#### Service Account Permissions
```yaml
rules:
- apiGroups: [""]
  resources: ["pods", "services", "configmaps"]
  verbs: ["get", "list", "watch", "patch"]
- apiGroups: ["apps"] 
  resources: ["deployments"]
  verbs: ["get", "list", "watch", "patch"]
- apiGroups: ["keda.sh"]
  resources: ["scaledobjects", "scaledjobs"]
  verbs: ["*"]
- apiGroups: ["http.keda.sh"]
  resources: ["httpscaledobjects"]
  verbs: ["*"]
- apiGroups: ["admissionregistration.k8s.io"]
  resources: ["mutatingwebhookconfigurations"]
  verbs: ["get", "list", "watch", "create", "update", "patch"]
```

## Data Flow Architecture

### 1. MCP Request Processing
```
MCP Client -> MCP Server -> KEDA Manager -> Kubernetes API -> KEDA Resources
```

### 2. HTTP Traffic Flow
```
HTTP Client -> HTTP Interceptor -> Service -> Application Pods
```

### 3. Scaling Event Flow
```
Trigger Event -> KEDA Operator -> HPA -> Deployment -> Pods -> Webhook Mutation
```

### 4. Graceful Termination Flow
```
Scale Down Signal -> Pod Termination -> PreStop Hook -> Graceful Shutdown -> Pod Removal
```

## Performance Architecture

### Resource Allocation

#### KEDA Components
| Component | CPU Request | CPU Limit | Memory Request | Memory Limit |
|-----------|-------------|-----------|----------------|--------------|
| Operator | 100m | 1000m | 128Mi | 1Gi |
| Metrics Server | 100m | 1000m | 128Mi | 1Gi |
| HTTP Operator | 100m | 500m | 128Mi | 512Mi |
| HTTP Interceptor | 100m | 1000m | 128Mi | 512Mi |

#### Webhook Server
| Component | CPU Request | CPU Limit | Memory Request | Memory Limit |
|-----------|-------------|-----------|----------------|--------------|
| MCP Server | 100m | 500m | 128Mi | 256Mi |

### Scaling Performance Metrics

#### Scale-to-Zero Performance
- **Detection Time**: 30-60 seconds (based on cooldown period)
- **Termination Time**: 60-120 seconds (graceful shutdown)
- **Resource Savings**: ~95% (only HTTP interceptor remains)

#### Scale-from-Zero Performance  
- **Cold Start Time**: 5-15 seconds (pod startup)
- **Request Queuing**: Up to 30 seconds
- **First Response Time**: 10-30 seconds total

### Optimization Strategies

#### HTTP Interceptor Optimization
```yaml
interceptor:
  replicas:
    min: 2  # High availability
    max: 10 # Handle traffic spikes
  resources:
    requests:
      cpu: 200m
      memory: 256Mi
```

#### KEDA Operator Tuning
```yaml
operator:
  watchNamespace: ""  # Watch all namespaces
  metricsBindAddress: ":8080"
  healthProbeBindAddress: ":8081"
  logLevel: "info"
  logEncoder: "console"
```

## High Availability Architecture

### Multi-Zone Deployment
```yaml
affinity:
  podAntiAffinity:
    preferredDuringSchedulingIgnoredDuringExecution:
    - weight: 100
      podAffinityTerm:
        labelSelector:
          matchLabels:
            app: keda-mcp-server
        topologyKey: "topology.kubernetes.io/zone"
```

### Health Checks
```yaml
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
```

## Monitoring & Observability

### Metrics Collection

#### KEDA Metrics
- `keda_scaler_metrics_value`
- `keda_scaledobject_scaling_replicas`
- `keda_scaledobject_scaling_max_replicas`
- `keda_scaledobject_paused`

#### HTTP Add-on Metrics
- `keda_http_scaledobject_current_replicas`
- `keda_http_pending_requests_total`
- `keda_http_interceptor_proxy_duration_seconds`

#### Webhook Metrics
- `webhook_admission_requests_total`
- `webhook_admission_duration_seconds`
- `webhook_mutations_applied_total`

### Logging Architecture

#### Log Levels
- **DEBUG**: Detailed request/response logging
- **INFO**: Operational events
- **WARN**: Non-critical issues
- **ERROR**: Critical failures

#### Log Aggregation
```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: fluent-bit-config
data:
  fluent-bit.conf: |
    [INPUT]
        Name tail
        Path /var/log/containers/*keda-mcp-server*.log
        Tag keda.webhook.*
    
    [OUTPUT]
        Name es
        Match keda.webhook.*
        Host elasticsearch.logging.svc.cluster.local
```

## Integration Patterns

### 1. CI/CD Integration
```yaml
# GitLab CI example
deploy_zero_scaling:
  script:
    - echo '{"method":"tools/call","params":{"name":"keda_apply","arguments":{"namespace":"'$CI_PROJECT_NAME'","deployment":"'$APP_NAME'"}}}' | ./keda-webhook-server
```

### 2. Infrastructure as Code
```terraform
resource "kubernetes_namespace" "app" {
  metadata {
    name = var.app_namespace
    labels = {
      "keda-webhook" = "enabled"
    }
  }
}
```

### 3. GitOps Integration
```yaml
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: zero-scaling-app
spec:
  source:
    path: manifests/
    repoURL: https://github.com/company/app
    targetRevision: main
  destination:
    namespace: production
    server: https://kubernetes.default.svc
  syncPolicy:
    automated:
      prune: true
      selfHeal: true
```

## Evolution & Extensibility

### Future Enhancements

1. **Multi-Trigger Support**:
   - Combine HTTP with other scalers (CPU, memory, custom metrics)
   - Complex scaling policies

2. **Advanced Traffic Management**:
   - Blue-green deployments with zero scaling
   - Canary releases with gradual traffic shifting

3. **Enhanced Monitoring**:
   - Distributed tracing for scaling events
   - Predictive scaling based on historical patterns

4. **Cost Optimization**:
   - Integration with cloud provider cost APIs
   - Automated cost reporting and recommendations

### Extension Points

1. **Custom Scalers**: Implement custom scaling triggers
2. **Webhook Plugins**: Add custom mutation logic
3. **MCP Tools**: Extend with additional management tools
4. **Monitoring Integration**: Add custom metrics and alerting

This architecture provides a robust, scalable foundation for zero-scaling applications while maintaining operational excellence and cost efficiency.