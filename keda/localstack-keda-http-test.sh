#!/bin/bash
# localstack-keda-http-test.sh - KEDA MCP HTTP 복원 기능 핵심 테스트
# LocalStack Pro 환경에서 HTTP 복원 기능의 정확성과 성능을 검증

set -e

# 색상 정의
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
CYAN='\033[0;36m'
NC='\033[0m'

# 로깅 함수들
log_info() { echo -e "${BLUE}ℹ️  $1${NC}"; }
log_success() { echo -e "${GREEN}✅ $1${NC}"; }
log_warning() { echo -e "${YELLOW}⚠️  $1${NC}"; }
log_error() { echo -e "${RED}❌ $1${NC}"; }
log_step() { echo -e "${PURPLE}🔥 $1${NC}"; }
log_test() { echo -e "${CYAN}🧪 $1${NC}"; }

# 전역 변수
TEST_NAMESPACE="default"
TEST_APP="nginx-test"
TEST_SERVICE="nginx-test"
RESULTS_FILE="keda-http-test-results.json"
PERFORMANCE_LOG="performance.log"

# 테스트 결과 초기화
echo '{"tests": [], "summary": {}}' > $RESULTS_FILE
echo "# KEDA HTTP 복원 성능 로그 - $(date)" > $PERFORMANCE_LOG

# 유틸리티 함수들
wait_for_pods() {
    local app=$1
    local expected_count=${2:-1}
    local timeout=${3:-60}
    
    log_info "$app Pod $expected_count개 준비 대기 (최대 ${timeout}초)..."
    for i in $(seq 1 $timeout); do
        local ready_pods=$(kubectl get pods -l app=$app -o jsonpath='{.items[?(@.status.phase=="Running")].metadata.name}' | wc -w)
        if [ "$ready_pods" -eq "$expected_count" ]; then
            log_success "$app Pod $expected_count개 준비 완료"
            return 0
        fi
        sleep 1
    done
    log_error "$app Pod 준비 시간 초과"
    return 1
}

wait_for_zero_pods() {
    local app=$1
    local timeout=${2:-120}
    
    log_info "$app Pod 0개로 스케일 다운 대기 (최대 ${timeout}초)..."
    for i in $(seq 1 $timeout); do
        local running_pods=$(kubectl get pods -l app=$app -o jsonpath='{.items[?(@.status.phase=="Running")].metadata.name}' | wc -w)
        if [ "$running_pods" -eq "0" ]; then
            log_success "$app Pod 0개로 스케일 다운 완료"
            return 0
        fi
        sleep 1
    done
    log_error "$app Pod 스케일 다운 시간 초과"
    return 1
}

record_test_result() {
    local test_name=$1
    local status=$2
    local duration=$3
    local details=$4
    
    local result="{\"name\": \"$test_name\", \"status\": \"$status\", \"duration\": $duration, \"details\": \"$details\"}"
    jq ".tests += [$result]" $RESULTS_FILE > temp.json && mv temp.json $RESULTS_FILE
}

measure_http_restoration_time() {
    local service_url=$1
    local test_name=$2
    
    log_test "HTTP 복원 시간 측정: $test_name"
    
    # Pod가 완전히 0개인지 확인
    local running_pods=$(kubectl get pods -l app=$TEST_APP -o jsonpath='{.items[?(@.status.phase=="Running")].metadata.name}' | wc -w)
    if [ "$running_pods" -ne "0" ]; then
        log_error "테스트 시작 조건 불만족: Pod가 0개가 아님 ($running_pods개)"
        return 1
    fi
    
    # HTTP 요청으로 복원 시간 측정
    local start_time=$(date +%s.%N)
    local response_code
    local end_time
    
    # 최대 30초 동안 HTTP 요청 시도
    for i in {1..30}; do
        if response_code=$(curl -s -o /dev/null -w "%{http_code}" --connect-timeout 2 --max-time 5 "$service_url" 2>/dev/null); then
            if [ "$response_code" = "200" ]; then
                end_time=$(date +%s.%N)
                break
            fi
        fi
        sleep 1
    done
    
    if [ -z "$end_time" ]; then
        log_error "HTTP 복원 실패: 30초 내 응답 없음"
        record_test_result "$test_name" "FAILED" 30.0 "No HTTP response within 30 seconds"
        return 1
    fi
    
    local duration=$(echo "$end_time - $start_time" | bc -l)
    
    echo "$test_name,$duration,$(date)" >> $PERFORMANCE_LOG
    
    if (( $(echo "$duration < 5.0" | bc -l) )); then
        log_success "HTTP 복원 성공: ${duration}초 (목표: <5초)"
        record_test_result "$test_name" "PASSED" "$duration" "HTTP restoration successful"
    else
        log_warning "HTTP 복원 느림: ${duration}초 (목표: <5초)"
        record_test_result "$test_name" "SLOW" "$duration" "HTTP restoration slow but functional"
    fi
    
    return 0
}

echo -e "${CYAN}"
echo "🧪 KEDA MCP HTTP 복원 기능 핵심 테스트"
echo "========================================"
echo -e "${NC}"

# 사전 조건 확인
if [ ! -f ".localstack-keda-ready" ]; then
    log_error "LocalStack KEDA 환경이 준비되지 않았습니다"
    log_info "먼저 ./localstack-keda-setup.sh를 실행하세요"
    exit 1
fi

if [ ! -f "./keda-mcp-server" ]; then
    log_error "KEDA MCP 서버가 빌드되지 않았습니다"
    exit 1
fi

# Phase 1: 테스트 애플리케이션 배포
log_step "Phase 1: 테스트 애플리케이션 배포 (3분)"

log_info "기존 테스트 리소스 정리..."
kubectl delete -f test-app.yaml --ignore-not-found=true || true
sleep 10

log_info "테스트 애플리케이션 배포..."
kubectl apply -f test-app.yaml

log_info "애플리케이션 준비 대기..."
wait_for_pods $TEST_APP 1 120

# 애플리케이션 기본 동작 확인
log_info "애플리케이션 기본 동작 확인..."
kubectl port-forward svc/$TEST_SERVICE 8080:80 &
PORT_FORWARD_PID=$!
sleep 5

if curl -s -f http://localhost:8080 >/dev/null; then
    log_success "테스트 애플리케이션 정상 동작 확인"
else
    log_error "테스트 애플리케이션 동작 실패"
    kill $PORT_FORWARD_PID 2>/dev/null || true
    exit 1
fi

# Phase 2: Zero Scaling 적용
log_step "Phase 2: Zero Scaling 적용 테스트 (5분)"

log_info "원본 Service Selector 백업..."
ORIGINAL_SELECTOR=$(kubectl get svc $TEST_SERVICE -o jsonpath='{.spec.selector}')
log_info "원본 Selector: $ORIGINAL_SELECTOR"

log_test "KEDA MCP - Zero Scaling 적용"
echo "{\"method\":\"tools/call\",\"params\":{\"name\":\"keda_apply\",\"arguments\":{\"namespace\":\"$TEST_NAMESPACE\",\"deployment\":\"$TEST_APP\"}}}" | ./keda-mcp-server > mcp_apply_result.json

# 적용 결과 확인
if jq -e '.success == true' mcp_apply_result.json >/dev/null; then
    log_success "Zero Scaling 적용 성공"
    record_test_result "zero_scaling_apply" "PASSED" 0 "Zero scaling applied successfully"
else
    log_error "Zero Scaling 적용 실패"
    jq '.' mcp_apply_result.json
    record_test_result "zero_scaling_apply" "FAILED" 0 "Zero scaling application failed"
    exit 1
fi

# HTTPScaledObject 생성 확인
log_info "HTTPScaledObject 생성 확인..."
if kubectl get httpscaledobjects "${TEST_APP}-httpscaledobject" -n $TEST_NAMESPACE >/dev/null 2>&1; then
    log_success "HTTPScaledObject 생성됨"
    record_test_result "httpscaledobject_creation" "PASSED" 0 "HTTPScaledObject created successfully"
else
    log_error "HTTPScaledObject 생성 실패"
    record_test_result "httpscaledobject_creation" "FAILED" 0 "HTTPScaledObject creation failed"
fi

# Service Selector 변경 확인
log_info "Service Selector 변경 확인..."
MODIFIED_SELECTOR=$(kubectl get svc $TEST_SERVICE -o jsonpath='{.spec.selector}')
log_info "변경된 Selector: $MODIFIED_SELECTOR"

if [[ "$MODIFIED_SELECTOR" == *"keda-add-ons-http-interceptor"* ]]; then
    log_success "Service가 HTTP Interceptor로 라우팅됨"
    record_test_result "service_routing_change" "PASSED" 0 "Service routed to HTTP Interceptor"
else
    log_error "Service 라우팅 변경 실패"
    record_test_result "service_routing_change" "FAILED" 0 "Service routing to Interceptor failed"
fi

# Zero로 스케일 다운 대기
log_info "Pod가 0개로 스케일 다운될 때까지 대기 (KEDA가 자동으로 수행)..."
sleep 60  # KEDA scaledownPeriod 대기

wait_for_zero_pods $TEST_APP 120

# Phase 3: HTTP 복원 기능 테스트
log_step "Phase 3: HTTP 복원 기능 테스트 (10분)"

# 여러 번의 HTTP 복원 테스트 수행
log_test "HTTP 복원 성능 테스트 (10회)"

RESTORATION_TIMES=()

for i in {1..10}; do
    log_test "테스트 $i/10 진행 중..."
    
    # Pod가 0개인지 확인
    if ! wait_for_zero_pods $TEST_APP 30; then
        log_warning "Pod가 아직 0개가 아님 - 강제 스케일 다운"
        kubectl scale deployment $TEST_APP --replicas=0
        wait_for_zero_pods $TEST_APP 60
    fi
    
    # HTTP 복원 시간 측정
    if measure_http_restoration_time "http://localhost:8080" "http_restoration_test_$i"; then
        log_success "테스트 $i 성공"
    else
        log_error "테스트 $i 실패"
    fi
    
    # 다음 테스트를 위해 Pod가 다시 0개로 되도록 대기
    sleep 30
done

# Phase 4: Service 복원 기능 테스트
log_step "Phase 4: Service 복원 기능 테스트 (3분)"

log_test "KEDA MCP - Zero Scaling 제거"
echo "{\"method\":\"tools/call\",\"params\":{\"name\":\"keda_remove\",\"arguments\":{\"namespace\":\"$TEST_NAMESPACE\",\"deployment\":\"$TEST_APP\"}}}" | ./keda-mcp-server > mcp_remove_result.json

# 제거 결과 확인
if jq -e '.success == true' mcp_remove_result.json >/dev/null; then
    log_success "Zero Scaling 제거 성공"
    record_test_result "zero_scaling_remove" "PASSED" 0 "Zero scaling removed successfully"
else
    log_error "Zero Scaling 제거 실패"
    jq '.' mcp_remove_result.json
    record_test_result "zero_scaling_remove" "FAILED" 0 "Zero scaling removal failed"
fi

# HTTPScaledObject 삭제 확인
log_info "HTTPScaledObject 삭제 확인..."
if kubectl get httpscaledobjects "${TEST_APP}-httpscaledobject" -n $TEST_NAMESPACE >/dev/null 2>&1; then
    log_error "HTTPScaledObject가 삭제되지 않음"
    record_test_result "httpscaledobject_cleanup" "FAILED" 0 "HTTPScaledObject still exists"
else
    log_success "HTTPScaledObject 삭제됨"
    record_test_result "httpscaledobject_cleanup" "PASSED" 0 "HTTPScaledObject deleted successfully"
fi

# Service Selector 복원 확인
log_info "Service Selector 복원 확인..."
sleep 5  # 복원 처리 시간 대기
RESTORED_SELECTOR=$(kubectl get svc $TEST_SERVICE -o jsonpath='{.spec.selector}')
log_info "복원된 Selector: $RESTORED_SELECTOR"

if [ "$RESTORED_SELECTOR" = "$ORIGINAL_SELECTOR" ]; then
    log_success "Service Selector 완전 복원됨"
    record_test_result "service_selector_restoration" "PASSED" 0 "Service selector fully restored"
else
    log_error "Service Selector 복원 실패"
    log_error "원본: $ORIGINAL_SELECTOR"
    log_error "현재: $RESTORED_SELECTOR"
    record_test_result "service_selector_restoration" "FAILED" 0 "Service selector restoration failed"
fi

# KEDA Annotations 제거 확인
log_info "KEDA Annotations 제거 확인..."
KEDA_ANNOTATIONS=$(kubectl get svc $TEST_SERVICE -o yaml | grep -c "keda.sh" || true)
if [ "$KEDA_ANNOTATIONS" -eq "0" ]; then
    log_success "모든 KEDA Annotations 제거됨"
    record_test_result "keda_annotations_cleanup" "PASSED" 0 "All KEDA annotations removed"
else
    log_warning "$KEDA_ANNOTATIONS개의 KEDA Annotation이 남아있음"
    record_test_result "keda_annotations_cleanup" "PARTIAL" 0 "$KEDA_ANNOTATIONS KEDA annotations remaining"
fi

# Phase 5: 최종 정상 동작 확인
log_step "Phase 5: 최종 정상 동작 확인 (2분)"

log_info "애플리케이션 정상 스케일링 복원 확인..."
wait_for_pods $TEST_APP 1 60

log_info "HTTP 서비스 정상 동작 확인..."
if curl -s -f http://localhost:8080 >/dev/null; then
    log_success "애플리케이션 최종 정상 동작 확인"
    record_test_result "final_functionality_check" "PASSED" 0 "Application working normally after restoration"
else
    log_error "애플리케이션 최종 동작 실패"
    record_test_result "final_functionality_check" "FAILED" 0 "Application not working after restoration"
fi

# 정리
kill $PORT_FORWARD_PID 2>/dev/null || true

# Phase 6: 결과 분석 및 리포트 생성
log_step "Phase 6: 테스트 결과 분석 (1분)"

# 성능 통계 계산
if [ -s "$PERFORMANCE_LOG" ]; then
    log_info "성능 통계 분석..."
    
    # 평균 복원 시간 계산
    AVG_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | awk '{sum+=$1} END {print sum/NR}')
    
    # 최소/최대 시간
    MIN_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | sort -n | head -1)
    MAX_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | sort -n | tail -1)
    
    log_success "성능 통계:"
    echo "  • 평균 복원 시간: ${AVG_TIME}초"
    echo "  • 최소 복원 시간: ${MIN_TIME}초"
    echo "  • 최대 복원 시간: ${MAX_TIME}초"
    
    # 결과 파일에 통계 추가
    jq ".summary += {\"avg_restoration_time\": $AVG_TIME, \"min_restoration_time\": $MIN_TIME, \"max_restoration_time\": $MAX_TIME}" $RESULTS_FILE > temp.json && mv temp.json $RESULTS_FILE
fi

# 전체 테스트 성공률 계산
TOTAL_TESTS=$(jq '.tests | length' $RESULTS_FILE)
PASSED_TESTS=$(jq '[.tests[] | select(.status == "PASSED")] | length' $RESULTS_FILE)
SUCCESS_RATE=$(echo "scale=1; $PASSED_TESTS * 100 / $TOTAL_TESTS" | bc -l)

jq ".summary += {\"total_tests\": $TOTAL_TESTS, \"passed_tests\": $PASSED_TESTS, \"success_rate\": $SUCCESS_RATE}" $RESULTS_FILE > temp.json && mv temp.json $RESULTS_FILE

echo
echo -e "${GREEN}🎉 KEDA HTTP 복원 기능 테스트 완료!${NC}"
echo "============================================="
echo -e "${BLUE}테스트 결과 요약:${NC}"
echo "  • 총 테스트: $TOTAL_TESTS개"
echo "  • 성공: $PASSED_TESTS개"
echo "  • 성공률: $SUCCESS_RATE%"

if [ -n "$AVG_TIME" ]; then
    echo "  • 평균 HTTP 복원 시간: ${AVG_TIME}초"
    
    if (( $(echo "$AVG_TIME < 5.0" | bc -l) )); then
        echo -e "  ${GREEN}✅ 성능 목표 달성 (<5초)${NC}"
    else
        echo -e "  ${YELLOW}⚠️  성능 목표 미달 (>5초)${NC}"
    fi
fi

echo ""
echo -e "${BLUE}상세 결과 파일:${NC}"
echo "  • JSON 결과: $RESULTS_FILE"
echo "  • 성능 로그: $PERFORMANCE_LOG"
echo "  • MCP 적용 결과: mcp_apply_result.json"
echo "  • MCP 제거 결과: mcp_remove_result.json"

if (( $(echo "$SUCCESS_RATE >= 90" | bc -l) )); then
    echo -e "${GREEN}🎯 품질 기준 달성: 성공률 90% 이상${NC}"
    exit 0
else
    echo -e "${YELLOW}⚠️  품질 기준 미달: 성공률 90% 미만${NC}"
    exit 1
fi