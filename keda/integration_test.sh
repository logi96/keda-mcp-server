#!/bin/bash
# integration_test.sh - 완전 자동화된 KEDA MCP Server 통합 테스트
# Docker Desktop K8s 환경 전용

set -euo pipefail

# 색상 정의
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# 로깅 함수들
log_info() { echo -e "${BLUE}[INFO]${NC} $1"; }
log_success() { echo -e "${GREEN}[SUCCESS]${NC} $1"; }
log_warning() { echo -e "${YELLOW}[WARNING]${NC} $1"; }
log_error() { echo -e "${RED}[ERROR]${NC} $1"; }

# 전역 변수
SERVER_PID=""
TEST_NAMESPACE="keda-test"
TEST_DEPLOYMENT="nginx-test"
TEST_SERVICE="nginx-service"
TEST_OUTPUT_DIR="test_outputs"
SERVER_LOG_FILE="$TEST_OUTPUT_DIR/server.log"
FAILED_TESTS=0
TOTAL_TESTS=0

# 정리 함수
cleanup() {
    log_info "🧹 Cleaning up test environment..."
    
    # 서버 프로세스 종료
    if [[ -n "$SERVER_PID" ]]; then
        log_info "Stopping MCP server (PID: $SERVER_PID)"
        kill -TERM "$SERVER_PID" 2>/dev/null || true
        wait "$SERVER_PID" 2>/dev/null || true
    fi
    
    # 테스트 리소스 정리
    log_info "Cleaning up Kubernetes test resources..."
    kubectl delete namespace "$TEST_NAMESPACE" --ignore-not-found=true 2>/dev/null || true
    
    # 임시 파일 정리
    rm -f keda-mcp-server
    rm -f test_request.json
    rm -f test_response.json
    
    log_success "Cleanup completed"
}

# 신호 처리기 등록
trap cleanup EXIT INT TERM

# 사전 요구 사항 확인
check_prerequisites() {
    log_info "🔍 Checking prerequisites..."
    
    # kubectl 확인
    if ! command -v kubectl &> /dev/null; then
        log_error "kubectl is not installed or not in PATH"
        exit 1
    fi
    
    # K8s 클러스터 연결 확인
    if ! kubectl cluster-info &> /dev/null; then
        log_error "Cannot connect to Kubernetes cluster. Is Docker Desktop K8s running?"
        exit 1
    fi
    
    # Go 확인
    if ! command -v go &> /dev/null; then
        log_error "Go is not installed or not in PATH"
        exit 1
    fi
    
    log_success "Prerequisites check passed"
}

# 테스트 환경 설정
setup_test_environment() {
    log_info "🏗️  Setting up test environment..."
    
    # 출력 디렉토리 생성
    mkdir -p "$TEST_OUTPUT_DIR"
    
    # 테스트 네임스페이스 생성
    log_info "Creating test namespace: $TEST_NAMESPACE"
    kubectl create namespace "$TEST_NAMESPACE" --dry-run=client -o yaml | kubectl apply -f -
    
    log_success "Test environment setup completed"
}

# 서버 빌드 및 시작
build_and_start_server() {
    log_info "🔨 Building KEDA MCP server..."
    GOWORK=off go build -o keda-mcp-server ./cmd/server
    
    log_info "🚀 Starting KEDA MCP server..."
    ./keda-mcp-server > "$SERVER_LOG_FILE" 2>&1 &
    SERVER_PID=$!
    
    # 서버 시작 대기
    sleep 2
    
    # 서버가 실행 중인지 확인
    if ! kill -0 "$SERVER_PID" 2>/dev/null; then
        log_error "MCP server failed to start. Check logs:"
        cat "$SERVER_LOG_FILE"
        exit 1
    fi
    
    log_success "MCP server started (PID: $SERVER_PID)"
}

# MCP 요청 실행 함수
execute_mcp_request() {
    local method="$1"
    local tool_name="$2"
    local params="$3"
    local expected_success="$4"
    local test_name="$5"
    
    TOTAL_TESTS=$((TOTAL_TESTS + 1))
    
    log_info "🧪 Test $TOTAL_TESTS: $test_name"
    
    # 요청 JSON 생성
    if [[ "$method" == "tools/call" ]]; then
        cat > test_request.json << EOF
{
    "method": "$method",
    "params": {
        "name": "$tool_name",
        "arguments": $params
    }
}
EOF
    else
        cat > test_request.json << EOF
{
    "method": "$method",
    "params": $params
}
EOF
    fi
    
    # 요청 실행 (타임아웃 10초)
    if timeout 10s bash -c "cat test_request.json | ./keda-mcp-server" > test_response.json 2>/dev/null; then
        # 응답 파싱
        local success=$(jq -r '.success // false' test_response.json 2>/dev/null || echo "false")
        local error_msg=$(jq -r '.error // ""' test_response.json 2>/dev/null || echo "")
        
        # 결과 검증
        if [[ "$success" == "$expected_success" ]]; then
            log_success "✅ $test_name - PASSED"
            log_info "   Response: $(jq -c '.result // {}' test_response.json 2>/dev/null || echo '{}')"
        else
            log_error "❌ $test_name - FAILED"
            log_error "   Expected success: $expected_success, Got: $success"
            if [[ -n "$error_msg" ]]; then
                log_error "   Error: $error_msg"
            fi
            FAILED_TESTS=$((FAILED_TESTS + 1))
        fi
    else
        log_error "❌ $test_name - FAILED (Timeout or execution error)"
        FAILED_TESTS=$((FAILED_TESTS + 1))
    fi
    
    # 결과 파일 저장
    cp test_response.json "$TEST_OUTPUT_DIR/test_${TOTAL_TESTS}_${test_name// /_}.json" 2>/dev/null || true
    
    echo ""
}

# 통합 테스트 실행
run_integration_tests() {
    log_info "🎯 Starting KEDA MCP Server integration tests..."
    echo ""
    
    # Test 1: 초기화
    execute_mcp_request "initialize" "" "{}" "true" "MCP Initialize"
    
    # Test 2: 도구 목록
    execute_mcp_request "tools/list" "" "{}" "true" "Tools List"
    
    # Test 3: KEDA 상태 확인 (KEDA가 설치되지 않았을 때)
    execute_mcp_request "tools/call" "keda_status" "{}" "false" "KEDA Status Check (No KEDA)"
    
    # Test 4: 테스트 디플로이먼트 생성
    execute_mcp_request "tools/call" "test_create_deployment" "{\"namespace\":\"$TEST_NAMESPACE\",\"name\":\"$TEST_DEPLOYMENT\",\"replicas\":2}" "true" "Create Test Deployment"
    
    # 디플로이먼트가 준비될 때까지 대기
    log_info "⏳ Waiting for deployment to be ready..."
    sleep 10
    
    # Test 5: 테스트 서비스 생성
    execute_mcp_request "tools/call" "test_create_service" "{\"namespace\":\"$TEST_NAMESPACE\",\"name\":\"$TEST_SERVICE\",\"deploymentName\":\"$TEST_DEPLOYMENT\"}" "true" "Create Test Service"
    
    # 서비스가 준비될 때까지 대기
    sleep 5
    
    # Test 6: 리소스 상태 확인
    execute_mcp_request "tools/call" "test_check_resources" "{\"namespace\":\"$TEST_NAMESPACE\",\"deploymentName\":\"$TEST_DEPLOYMENT\",\"serviceName\":\"$TEST_SERVICE\"}" "true" "Check Test Resources"
    
    # Test 7: 트래픽 시뮬레이션
    execute_mcp_request "tools/call" "test_simulate_traffic" "{\"namespace\":\"$TEST_NAMESPACE\",\"serviceName\":\"$TEST_SERVICE\",\"requestCount\":5}" "true" "Simulate Traffic"
    
    # Test 8: KEDA 설치 (Docker Desktop 환경에서는 권한 문제로 실패할 수 있음)
    log_warning "⚠️  KEDA installation may fail in Docker Desktop due to RBAC permissions"
    execute_mcp_request "tools/call" "keda_install" "{\"kubernetesVersion\":\"1.29\",\"httpAddonEnabled\":true}" "false" "KEDA Install (Expected to fail)"
    
    # Test 9: Zero Scaling 적용 (KEDA 없이는 실패)
    execute_mcp_request "tools/call" "keda_apply" "{\"namespace\":\"$TEST_NAMESPACE\",\"deployment\":\"$TEST_DEPLOYMENT\"}" "false" "Apply Zero Scaling (No KEDA)"
    
    # Test 10: 테스트 리소스 정리
    execute_mcp_request "tools/call" "test_cleanup" "{\"namespace\":\"$TEST_NAMESPACE\"}" "true" "Cleanup Test Resources"
    
    echo ""
}

# 테스트 결과 요약
print_test_summary() {
    log_info "📊 Test Results Summary"
    echo "=========================="
    echo "Total Tests: $TOTAL_TESTS"
    echo "Passed: $((TOTAL_TESTS - FAILED_TESTS))"
    echo "Failed: $FAILED_TESTS"
    echo ""
    
    if [[ $FAILED_TESTS -eq 0 ]]; then
        log_success "🎉 All tests passed!"
        echo ""
        log_info "💡 Next steps for full KEDA testing:"
        echo "   1. Install KEDA manually: helm repo add kedacore https://kedacore.github.io/charts"
        echo "   2. helm install keda kedacore/keda --namespace keda-system --create-namespace"
        echo "   3. Re-run this test to verify KEDA integration"
    else
        log_error "❌ $FAILED_TESTS test(s) failed"
        echo ""
        log_info "📁 Check test outputs in: $TEST_OUTPUT_DIR/"
        log_info "📋 Server logs available at: $SERVER_LOG_FILE"
        return 1
    fi
}

# 실제 K8s 리소스 검증
verify_kubernetes_resources() {
    log_info "🔍 Verifying Kubernetes resources..."
    
    # 네임스페이스 확인
    if kubectl get namespace "$TEST_NAMESPACE" &>/dev/null; then
        log_success "✅ Test namespace exists"
    else
        log_warning "⚠️  Test namespace not found (may have been cleaned up)"
    fi
    
    # 리소스 카운트 확인
    local deployments=$(kubectl get deployments -n "$TEST_NAMESPACE" 2>/dev/null | grep -c "$TEST_DEPLOYMENT" || echo "0")
    local services=$(kubectl get services -n "$TEST_NAMESPACE" 2>/dev/null | grep -c "$TEST_SERVICE" || echo "0")
    
    log_info "📈 Resource counts after cleanup:"
    echo "   Deployments: $deployments"
    echo "   Services: $services"
    echo ""
}

# 메인 실행 함수
main() {
    echo ""
    log_info "🚀 KEDA MCP Server Integration Test Suite"
    log_info "=========================================="
    echo ""
    
    check_prerequisites
    setup_test_environment
    build_and_start_server
    run_integration_tests
    verify_kubernetes_resources
    print_test_summary
}

# 스크립트 실행
main "$@"