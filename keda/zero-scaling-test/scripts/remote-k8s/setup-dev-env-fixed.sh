#!/bin/bash
# AIDA Dev Environment Setup Script - Fixed Version
# Comprehensive setup for dev environment with real K8s cluster

set -e

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Configuration
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PROJECT_ROOT="$(dirname "$SCRIPT_DIR")"
ENV_FILE="$PROJECT_ROOT/.env.dev"

# Remote configuration
REMOTE_HOST="192.168.254.220"
REMOTE_USER="wondermove"
REMOTE_PASSWORD="Wonder9595!!"
LOCAL_K8S_PORT="6443"
LOCAL_PG_PORT="5432"
LOCAL_REDIS_PORT="6379"
LOCAL_CLICKHOUSE_PORT="8123"

# Kubeconfig
KUBECONFIG_DIR="$HOME/.kube/remote-clusters"
KUBECONFIG_PATH="$KUBECONFIG_DIR/master-config"

# PID files for process management
PID_DIR="$PROJECT_ROOT/.dev-env-pids"
SSH_TUNNEL_PID_FILE="$PID_DIR/ssh-tunnel.pid"
PG_FORWARD_PID_FILE="$PID_DIR/pg-forward.pid"
REDIS_FORWARD_PID_FILE="$PID_DIR/redis-forward.pid"
CLICKHOUSE_FORWARD_PID_FILE="$PID_DIR/clickhouse-forward.pid"

# Logging functions
log_info() {
    echo -e "${BLUE}ℹ️  $1${NC}"
}

log_success() {
    echo -e "${GREEN}✅ $1${NC}"
}

log_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
}

log_error() {
    echo -e "${RED}❌ $1${NC}"
}

# Cleanup function
cleanup_processes() {
    log_info "Cleaning up dev environment processes..."
    
    # Stop port forwarding processes
    for pid_file in "$PG_FORWARD_PID_FILE" "$REDIS_FORWARD_PID_FILE" "$CLICKHOUSE_FORWARD_PID_FILE"; do
        if [ -f "$pid_file" ]; then
            pid=$(cat "$pid_file")
            if kill -0 "$pid" 2>/dev/null; then
                kill "$pid" 2>/dev/null && log_success "Stopped process $pid"
            fi
            rm -f "$pid_file"
        fi
    done
    
    # Stop SSH tunnel
    if [ -f "$SSH_TUNNEL_PID_FILE" ]; then
        pid=$(cat "$SSH_TUNNEL_PID_FILE")
        if kill -0 "$pid" 2>/dev/null; then
            kill "$pid" 2>/dev/null && log_success "SSH tunnel stopped"
        fi
        rm -f "$SSH_TUNNEL_PID_FILE"
    fi
    
    # Stop any remaining processes on our ports
    for port in $LOCAL_K8S_PORT $LOCAL_PG_PORT $LOCAL_REDIS_PORT $LOCAL_CLICKHOUSE_PORT; do
        if lsof -ti :$port > /dev/null 2>&1; then
            log_warning "Killing remaining process on port $port"
            lsof -ti :$port | xargs kill -9 2>/dev/null || true
        fi
    done
}

# Check prerequisites
check_prerequisites() {
    log_info "Checking dev environment prerequisites..."
    
    # Check required commands
    for cmd in kubectl sshpass ssh; do
        if ! command -v $cmd > /dev/null 2>&1; then
            log_error "$cmd is not installed"
            return 1
        fi
    done
    
    # Test SSH connectivity
    if ! ping -c 1 "$REMOTE_HOST" > /dev/null 2>&1; then
        log_error "Cannot reach remote host $REMOTE_HOST"
        return 1
    fi
    
    # Test SSH authentication
    if ! sshpass -p "$REMOTE_PASSWORD" ssh -o ConnectTimeout=5 -o StrictHostKeyChecking=no ${REMOTE_USER}@${REMOTE_HOST} "echo 'SSH test'" > /dev/null 2>&1; then
        log_error "SSH authentication failed"
        return 1
    fi
    
    log_success "Prerequisites check passed"
    return 0
}

# Setup SSH tunnel for K8s API
setup_k8s_tunnel() {
    log_info "Setting up K8s API tunnel..."
    
    # Stop Mock K8s API if running
    if docker ps --format "table {{.Names}}" | grep -q "aida-mock-k8s-api"; then
        log_info "Stopping Mock K8s API container..."
        docker stop aida-mock-k8s-api > /dev/null 2>&1 || true
    fi
    
    # Kill any existing process on port 6443
    if lsof -ti :$LOCAL_K8S_PORT > /dev/null 2>&1; then
        log_warning "Killing existing process on port $LOCAL_K8S_PORT"
        lsof -ti :$LOCAL_K8S_PORT | xargs kill -9 2>/dev/null || true
        sleep 2
    fi
    
    # Create SSH tunnel
    sshpass -p "$REMOTE_PASSWORD" ssh -f -N -L ${LOCAL_K8S_PORT}:localhost:6443 ${REMOTE_USER}@${REMOTE_HOST}
    
    # Find and save SSH tunnel PID
    sleep 2
    SSH_PID=$(ps aux | grep "ssh.*${LOCAL_K8S_PORT}:localhost:6443" | grep -v grep | awk '{print $2}')
    if [ -n "$SSH_PID" ]; then
        mkdir -p "$PID_DIR"
        echo "$SSH_PID" > "$SSH_TUNNEL_PID_FILE"
        log_success "K8s API tunnel established (PID: $SSH_PID)"
    else
        log_error "Failed to create K8s API tunnel"
        return 1
    fi
}

# Setup kubeconfig
setup_kubeconfig() {
    log_info "Configuring kubeconfig..."
    
    mkdir -p "$KUBECONFIG_DIR"
    
    # Download kubeconfig from remote
    sshpass -p "$REMOTE_PASSWORD" scp -o StrictHostKeyChecking=no ${REMOTE_USER}@${REMOTE_HOST}:~/.kube/config "$KUBECONFIG_PATH.temp"
    
    # Modify kubeconfig for local tunnel
    sed 's/https:\/\/[^:]*:6443/https:\/\/localhost:6443/' "$KUBECONFIG_PATH.temp" > "$KUBECONFIG_PATH.temp2"
    
    # Add insecure-skip-tls-verify
    cat > "$KUBECONFIG_PATH" << 'EOF'
apiVersion: v1
clusters:
- cluster:
    insecure-skip-tls-verify: true
    server: https://localhost:6443
  name: cluster.local
contexts:
- context:
    cluster: cluster.local
    user: kubernetes-admin
  name: kubernetes-admin@cluster.local
current-context: kubernetes-admin@cluster.local
kind: Config
preferences: {}
users:
EOF
    
    # Extract user section from original config
    grep -A 20 "^users:" "$KUBECONFIG_PATH.temp" >> "$KUBECONFIG_PATH"
    
    rm -f "$KUBECONFIG_PATH.temp" "$KUBECONFIG_PATH.temp2"
    
    # Test kubectl connectivity
    if KUBECONFIG="$KUBECONFIG_PATH" kubectl cluster-info > /dev/null 2>&1; then
        log_success "Kubeconfig configured and tested successfully"
    else
        log_error "Kubeconfig test failed"
        return 1
    fi
}

# Setup port forwarding
setup_port_forwarding() {
    log_info "Setting up port forwarding for services..."
    
    export KUBECONFIG="$KUBECONFIG_PATH"
    mkdir -p "$PID_DIR"
    
    # PostgreSQL port forwarding
    kubectl port-forward -n observability svc/postgresql $LOCAL_PG_PORT:5432 > /dev/null 2>&1 &
    echo $! > "$PG_FORWARD_PID_FILE"
    log_success "PostgreSQL port forwarding started (PID: $!)"
    
    # Wait a bit and check if services are accessible
    sleep 3
    
    # Check if port forwarding is working
    if nc -z localhost $LOCAL_PG_PORT 2>/dev/null; then
        log_success "PostgreSQL accessible on port $LOCAL_PG_PORT"
    else
        log_warning "PostgreSQL port forwarding may not be ready"
    fi
    
    # ClickHouse port forwarding
    kubectl port-forward -n observability svc/clickhouse $LOCAL_CLICKHOUSE_PORT:8123 > /dev/null 2>&1 &
    echo $! > "$CLICKHOUSE_FORWARD_PID_FILE"
    log_success "ClickHouse port forwarding started (PID: $!)"
    
    sleep 2
    if nc -z localhost $LOCAL_CLICKHOUSE_PORT 2>/dev/null; then
        log_success "ClickHouse accessible on port $LOCAL_CLICKHOUSE_PORT"
    else
        log_warning "ClickHouse port forwarding may not be ready"
    fi
}

# Create dev environment configuration
create_dev_config() {
    log_info "Creating dev environment configuration..."
    
    cat > "$ENV_FILE" << EOF
# Dev Environment Configuration - Real K8s Cluster
# Generated on $(date)

# Node.js Environment
NODE_ENV=development
LOG_LEVEL=info

# Gateway Agent
GATEWAY_PORT=8000
WEBHOOK_SECRET=DevSecret123AbC
GATEWAY_HEALTH_CHECK_INTERVAL=30000

# Smart Investigator
INVESTIGATOR_PORT=8001
MAX_CONCURRENT_TASKS=5
TASK_TIMEOUT=180000

# K8s Health Analyzer
K8S_ANALYZER_PORT=8002
ALERT_STORM_THRESHOLD=1000
BATCH_SIZE=100

# Database (Remote via SSH tunnel)
DATABASE_URL=postgresql://postgres:Wonder9595!!@localhost:$LOCAL_PG_PORT/postgres
DB_HOST=localhost
DB_PORT=$LOCAL_PG_PORT
DB_USER=postgres
DB_PASSWORD=Wonder9595!!
DB_NAME=postgres
DB_SSL_MODE=prefer
DB_POOL_MIN=2
DB_POOL_MAX=20

# Redis (Remote via port forwarding) - Simulated
REDIS_URL=redis://localhost:$LOCAL_REDIS_PORT
REDIS_HOST=localhost
REDIS_PORT=$LOCAL_REDIS_PORT
REDIS_PASSWORD=
REDIS_DB=0

# ClickHouse (Remote via SSH tunnel)
CLICKHOUSE_URL=http://localhost:$LOCAL_CLICKHOUSE_PORT
CLICKHOUSE_HOST=localhost
CLICKHOUSE_PORT=$LOCAL_CLICKHOUSE_PORT
CLICKHOUSE_USER=default
CLICKHOUSE_PASSWORD=
CLICKHOUSE_DATABASE=default

# Real Kubernetes Configuration
KUBERNETES_MODE=real
KUBECONFIG=$KUBECONFIG_PATH
K8S_NAMESPACE_WHITELIST=default,observability,kube-system,monitoring
COMMAND_VALIDATION_ENABLED=true
READ_ONLY_MODE=true
KUBECTL_TIMEOUT=30000

# A2A Protocol
A2A_DISCOVERY_ENABLED=true
A2A_TASK_TIMEOUT=180000
A2A_MAX_RETRIES=3
A2A_HEARTBEAT_INTERVAL=30000

# Security
JWT_SECRET=dev-environment-jwt-secret-key-456
ENCRYPTION_KEY=dev-environment-encryption-key-789
API_KEY=dev-environment-api-key-012

# Monitoring & Metrics
METRICS_ENABLED=true
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4317
HEALTH_CHECK_PORT=8080

# Performance Settings
MAX_MEMORY_USAGE=1024
CPU_LIMIT=2000
CONNECTION_POOL_SIZE=50
CACHE_TTL=7200

# Alert Processing
ALERT_QUEUE_SIZE=5000
ALERT_BATCH_SIZE=50
ALERT_PROCESSING_TIMEOUT=300000

# Development Settings
ENABLE_DEBUG_LOGS=true
ENABLE_HEALTH_CHECKS=true
ENABLE_METRICS_COLLECTION=true
ENABLE_REAL_K8S=true
EOF
    
    log_success "Dev environment configuration created at $ENV_FILE"
}

# Validate setup
validate_setup() {
    log_info "Validating dev environment setup..."
    
    # Test K8s connectivity
    export KUBECONFIG="$KUBECONFIG_PATH"
    if kubectl get nodes > /dev/null 2>&1; then
        node_count=$(kubectl get nodes --no-headers | wc -l)
        log_success "K8s cluster accessible ($node_count nodes)"
    else
        log_error "K8s cluster not accessible"
        return 1
    fi
    
    # Test namespace access
    for ns in default observability kube-system; do
        if kubectl get namespace "$ns" > /dev/null 2>&1; then
            log_success "Namespace '$ns' accessible"
        else
            log_warning "Namespace '$ns' not accessible"
        fi
    done
    
    # Test PostgreSQL connection
    if nc -z localhost $LOCAL_PG_PORT 2>/dev/null; then
        log_success "PostgreSQL port accessible"
    else
        log_warning "PostgreSQL port not accessible"
    fi
    
    # Test ClickHouse connection
    if nc -z localhost $LOCAL_CLICKHOUSE_PORT 2>/dev/null; then
        log_success "ClickHouse port accessible"
    else
        log_warning "ClickHouse port not accessible"
    fi
    
    log_success "Dev environment validation completed"
}

# Status check
status_check() {
    log_info "Dev environment status:"
    echo ""
    
    # Check SSH tunnel
    if [ -f "$SSH_TUNNEL_PID_FILE" ] && kill -0 "$(cat "$SSH_TUNNEL_PID_FILE")" 2>/dev/null; then
        log_success "K8s tunnel: Active (port $LOCAL_K8S_PORT)"
    else
        log_error "K8s tunnel: Inactive"
    fi
    
    # Check PostgreSQL forwarding
    if [ -f "$PG_FORWARD_PID_FILE" ] && kill -0 "$(cat "$PG_FORWARD_PID_FILE")" 2>/dev/null; then
        log_success "PostgreSQL: Active (port $LOCAL_PG_PORT)"
    else
        log_error "PostgreSQL: Inactive"
    fi
    
    # Check ClickHouse forwarding
    if [ -f "$CLICKHOUSE_FORWARD_PID_FILE" ] && kill -0 "$(cat "$CLICKHOUSE_FORWARD_PID_FILE")" 2>/dev/null; then
        log_success "ClickHouse: Active (port $LOCAL_CLICKHOUSE_PORT)"
    else
        log_error "ClickHouse: Inactive"
    fi
    
    echo ""
    echo "📊 Service URLs:"
    echo "  • K8s API: https://localhost:$LOCAL_K8S_PORT"
    echo "  • PostgreSQL: localhost:$LOCAL_PG_PORT"
    echo "  • ClickHouse: http://localhost:$LOCAL_CLICKHOUSE_PORT"
    echo ""
    echo "🔧 Usage:"
    echo "  export KUBECONFIG=$KUBECONFIG_PATH"
    echo "  kubectl get nodes"
    echo "  npm run dev:all"
}

# Main execution
case "${1:-start}" in
    start)
        log_info "Starting dev environment setup..."
        check_prerequisites
        cleanup_processes
        setup_k8s_tunnel
        setup_kubeconfig
        setup_port_forwarding
        create_dev_config
        validate_setup
        log_success "Dev environment setup completed successfully!"
        echo ""
        status_check
        ;;
    stop)
        log_info "Stopping dev environment..."
        cleanup_processes
        log_success "Dev environment stopped"
        ;;
    restart)
        log_info "Restarting dev environment..."
        cleanup_processes
        sleep 2
        $0 start
        ;;
    status)
        status_check
        ;;
    *)
        echo "Usage: $0 {start|stop|restart|status}"
        echo ""
        echo "Commands:"
        echo "  start   - Start dev environment with K8s cluster access"
        echo "  stop    - Stop all dev environment processes"
        echo "  restart - Restart dev environment"
        echo "  status  - Show current status"
        exit 1
        ;;
esac