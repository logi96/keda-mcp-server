#!/bin/bash
# AIDA Dev Environment Validation Script - Fixed Version
# Comprehensive validation for dev environment with real K8s cluster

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
LOCAL_K8S_PORT="6443"
LOCAL_PG_PORT="5432"
LOCAL_REDIS_PORT="6379"
LOCAL_CLICKHOUSE_PORT="8123"

# Kubeconfig
KUBECONFIG_PATH="$HOME/.kube/remote-clusters/master-config"

# Test results
TESTS_PASSED=0
TESTS_FAILED=0
TESTS_WARNINGS=0

# Logging functions
log_info() {
    echo -e "${BLUE}ℹ️  $1${NC}"
}

log_success() {
    echo -e "${GREEN}✅ $1${NC}"
    ((TESTS_PASSED++))
}

log_warning() {
    echo -e "${YELLOW}⚠️  $1${NC}"
    ((TESTS_WARNINGS++))
}

log_error() {
    echo -e "${RED}❌ $1${NC}"
    ((TESTS_FAILED++))
}

# Test helper functions
test_command() {
    local command="$1"
    local description="$2"
    local expected_exit_code="${3:-0}"
    
    if eval "$command" > /dev/null 2>&1; then
        if [ $? -eq "$expected_exit_code" ]; then
            log_success "$description"
            return 0
        fi
    fi
    
    log_error "$description"
    return 1
}

test_port() {
    local host="$1"
    local port="$2"
    local description="$3"
    
    if nc -z "$host" "$port" 2>/dev/null; then
        log_success "$description"
        return 0
    else
        log_error "$description"
        return 1
    fi
}

test_k8s_command() {
    local command="$1"
    local description="$2"
    local timeout="${3:-10}"
    
    export KUBECONFIG="$KUBECONFIG_PATH"
    
    if timeout "$timeout" kubectl $command > /dev/null 2>&1; then
        log_success "$description"
        return 0
    else
        log_error "$description"
        return 1
    fi
}

echo "🧪 AIDA Dev Environment Validation - Fixed Version"
echo "================================================"
echo ""

# 1. Prerequisites Tests
log_info "1. Prerequisites Tests"
echo "----------------------"

test_command "[ -f '$ENV_FILE' ]" "Dev environment file exists"
test_command "[ -f '$KUBECONFIG_PATH' ]" "Kubeconfig file exists"
test_command "command -v kubectl" "kubectl is installed"
test_command "command -v sshpass" "sshpass is installed"

echo ""

# 2. Network Connectivity Tests
log_info "2. Network Connectivity Tests"
echo "-----------------------------"

# Test SSH connectivity to remote host
if ping -c 1 "$REMOTE_HOST" > /dev/null 2>&1; then
    log_success "Remote host ($REMOTE_HOST) is reachable"
else
    log_error "Remote host ($REMOTE_HOST) is not reachable"
fi

# Test SSH login
if sshpass -p "Wonder9595!!" ssh -o ConnectTimeout=5 -o StrictHostKeyChecking=no ${REMOTE_USER}@${REMOTE_HOST} "echo 'SSH connection test'" > /dev/null 2>&1; then
    log_success "SSH authentication to remote host works"
else
    log_error "SSH authentication to remote host failed"
fi

echo ""

# 3. SSH Tunnel Status Tests
log_info "3. SSH Tunnel Status Tests"
echo "--------------------------"

test_port "localhost" "$LOCAL_K8S_PORT" "K8s API tunnel (port $LOCAL_K8S_PORT) is active"
test_port "localhost" "$LOCAL_PG_PORT" "PostgreSQL tunnel (port $LOCAL_PG_PORT) is active"
test_port "localhost" "$LOCAL_CLICKHOUSE_PORT" "ClickHouse tunnel (port $LOCAL_CLICKHOUSE_PORT) is active"

echo ""

# 4. Kubernetes Cluster Tests
log_info "4. Kubernetes Cluster Tests"
echo "---------------------------"

export KUBECONFIG="$KUBECONFIG_PATH"

# Test basic K8s connectivity with proper flags
if kubectl cluster-info > /dev/null 2>&1; then
    log_success "K8s cluster connectivity"
else
    log_error "K8s cluster connectivity"
fi

test_k8s_command "get nodes" "K8s nodes accessible"
test_k8s_command "get namespaces" "K8s namespaces accessible"

# Test specific namespaces
test_k8s_command "get pods -n default" "Default namespace access"
test_k8s_command "get pods -n kube-system" "Kube-system namespace access"
test_k8s_command "get pods -n observability" "Observability namespace access"

# Test system health
if kubectl get nodes --no-headers 2>/dev/null | grep -q "Ready"; then
    node_count=$(kubectl get nodes --no-headers 2>/dev/null | wc -l | tr -d ' ')
    log_success "K8s cluster has $node_count Ready nodes"
else
    log_error "No Ready nodes found in K8s cluster"
fi

echo ""

# 5. Database Connectivity Tests
log_info "5. Database Connectivity Tests"
echo "------------------------------"

# Test PostgreSQL pod access
test_k8s_command "get pods -n observability -l app=postgresql" "PostgreSQL pod accessible via K8s"

# Test direct PostgreSQL connection
if nc -z localhost $LOCAL_PG_PORT 2>/dev/null; then
    log_success "PostgreSQL port connectivity works"
else
    log_warning "PostgreSQL port not accessible"
fi

# Test ClickHouse connection
if curl -s http://localhost:$LOCAL_CLICKHOUSE_PORT/ping > /dev/null 2>&1; then
    log_success "ClickHouse HTTP connectivity works"
else
    log_warning "ClickHouse HTTP connection failed"
fi

echo ""

# 6. Real K8s Operations Tests
log_info "6. Real K8s Operations Tests"
echo "----------------------------"

# Test various K8s operations
test_k8s_command "version --client" "Kubectl version check"
test_k8s_command "get events --all-namespaces" "Cluster events accessible"

# Test namespace-specific operations
for namespace in default kube-system observability monitoring; do
    if kubectl get namespace "$namespace" > /dev/null 2>&1; then
        test_k8s_command "get pods -n $namespace" "Pods in $namespace namespace accessible"
    else
        log_warning "Namespace $namespace not found"
    fi
done

echo ""

# 7. Performance Tests
log_info "7. Performance Tests"
echo "--------------------"

# Test response times for basic operations
start_time=$(date +%s%N)
kubectl get nodes > /dev/null 2>&1
end_time=$(date +%s%N)
response_time=$((($end_time - $start_time) / 1000000)) # Convert to milliseconds

if [ "$response_time" -lt 2000 ]; then
    log_success "K8s response time: ${response_time}ms (< 2000ms)"
    ((TESTS_PASSED++))
else
    log_warning "K8s response time: ${response_time}ms (>= 2000ms)"
    ((TESTS_WARNINGS++))
fi

# Test concurrent operations
log_info "Testing concurrent K8s operations..."
start_time=$(date +%s)
kubectl get nodes > /dev/null 2>&1 &
kubectl get namespaces > /dev/null 2>&1 &
kubectl get pods --all-namespaces > /dev/null 2>&1 &
wait
end_time=$(date +%s)
concurrent_time=$((end_time - start_time))

if [ "$concurrent_time" -lt 5 ]; then
    log_success "Concurrent operations completed in ${concurrent_time}s (< 5s)"
    ((TESTS_PASSED++))
else
    log_warning "Concurrent operations took ${concurrent_time}s (>= 5s)"
    ((TESTS_WARNINGS++))
fi

echo ""

# 8. Security Validation Tests
log_info "8. Security Validation Tests"
echo "----------------------------"

# Check kubeconfig security
if [ -r "$KUBECONFIG_PATH" ]; then
    log_success "Kubeconfig file is readable"
    
    # Check if it contains the right server
    if grep -q "localhost:6443" "$KUBECONFIG_PATH"; then
        log_success "Kubeconfig points to tunneled endpoint"
    else
        log_error "Kubeconfig does not point to tunneled endpoint"
    fi
    
    # Check if insecure-skip-tls-verify is set
    if grep -q "insecure-skip-tls-verify" "$KUBECONFIG_PATH"; then
        log_success "TLS verification bypass configured"
    else
        log_warning "TLS verification bypass not configured"
    fi
else
    log_error "Kubeconfig file is not readable"
fi

# Check environment variables
if [ -f "$ENV_FILE" ]; then
    source "$ENV_FILE"
    
    if [ "$KUBERNETES_MODE" = "real" ]; then
        log_success "Kubernetes mode is set to 'real'"
    else
        log_warning "Kubernetes mode is not set to 'real'"
    fi
    
    if [ -n "$K8S_NAMESPACE_WHITELIST" ]; then
        log_success "Namespace whitelist is configured"
    else
        log_warning "Namespace whitelist is not configured"
    fi
    
    if [ "$READ_ONLY_MODE" = "true" ]; then
        log_success "Read-only mode is enabled"
    else
        log_warning "Read-only mode is not explicitly enabled"
    fi
else
    log_warning "Dev environment configuration file not found"
fi

echo ""

# 9. Service Integration Tests
log_info "9. Service Integration Tests"
echo "----------------------------"

# Test actual K8s services in observability namespace
if kubectl get svc -n observability postgresql > /dev/null 2>&1; then
    log_success "PostgreSQL service found in observability namespace"
else
    log_warning "PostgreSQL service not found in observability namespace"
fi

if kubectl get svc -n observability clickhouse > /dev/null 2>&1; then
    log_success "ClickHouse service found in observability namespace"
else
    log_warning "ClickHouse service not found in observability namespace"
fi

if kubectl get svc -n observability grafana > /dev/null 2>&1; then
    log_success "Grafana service found in observability namespace"
else
    log_warning "Grafana service not found in observability namespace"
fi

echo ""

# 10. Real K8s Executor Test
log_info "10. Real K8s Executor Test"
echo "-------------------------"

# Test if we can run the commands that AIDA would actually use
test_commands=(
    "get nodes -o wide"
    "top nodes"
    "get pods --all-namespaces"
    "get events --all-namespaces --sort-by=.lastTimestamp"
    "describe nodes"
)

for cmd in "${test_commands[@]}"; do
    if kubectl $cmd > /dev/null 2>&1; then
        log_success "Command 'kubectl $cmd' successful"
    else
        log_warning "Command 'kubectl $cmd' failed"
    fi
done

echo ""

# Summary
echo "📊 Dev Environment Validation Summary"
echo "====================================="
echo -e "${GREEN}✅ Passed: $TESTS_PASSED${NC}"
echo -e "${YELLOW}⚠️  Warnings: $TESTS_WARNINGS${NC}"
echo -e "${RED}❌ Failed: $TESTS_FAILED${NC}"
echo ""

# Exit status and recommendations
if [ "$TESTS_FAILED" -eq 0 ]; then
    if [ "$TESTS_WARNINGS" -eq 0 ]; then
        echo -e "${GREEN}🎉 Dev environment is fully operational and ready for development!${NC}"
        echo ""
        echo "🚀 Next Steps:"
        echo "  • Start development: npm run dev:all"
        echo "  • Run integration tests: npm run test:dev-integration"
        echo "  • Test K8s operations: kubectl get nodes"
        echo "  • Access services:"
        echo "    - PostgreSQL: localhost:$LOCAL_PG_PORT"
        echo "    - ClickHouse: http://localhost:$LOCAL_CLICKHOUSE_PORT"
        echo "    - K8s API: https://localhost:$LOCAL_K8S_PORT"
        exit 0
    else
        echo -e "${YELLOW}⚠️  Dev environment is operational with some warnings.${NC}"
        echo ""
        echo "🔧 Recommended Actions:"
        echo "  • Review warning messages above"
        echo "  • Most warnings are non-critical for development"
        echo "  • Environment is ready for use"
        exit 0
    fi
else
    echo -e "${RED}❌ Dev environment has critical issues that need to be resolved.${NC}"
    echo ""
    echo "🛠️  Troubleshooting Steps:"
    echo "  • Check SSH connectivity: ping $REMOTE_HOST"
    echo "  • Restart dev environment: ./scripts/setup-dev-env-fixed.sh restart"
    echo "  • Verify kubeconfig: kubectl --kubeconfig $KUBECONFIG_PATH get nodes"
    echo "  • Check process status: ./scripts/setup-dev-env-fixed.sh status"
    exit 1
fi