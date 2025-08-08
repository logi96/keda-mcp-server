#!/bin/bash
# localstack-keda-validation.sh - KEDA MCP HTTP 복원 기능 종합 품질 검증
# 모든 테스트 결과를 분석하고 품질 기준에 따라 최종 검증 수행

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
log_validate() { echo -e "${CYAN}🔍 $1${NC}"; }

# 품질 기준 정의
PERFORMANCE_TARGET_SEC=5.0
SUCCESS_RATE_TARGET=90
MIN_TEST_COUNT=10

# 결과 파일들
RESULTS_FILE="keda-http-test-results.json"
PERFORMANCE_LOG="performance.log"
VALIDATION_REPORT="validation-report.json"

echo -e "${CYAN}"
echo "🔍 KEDA MCP HTTP 복원 기능 - 종합 품질 검증"
echo "============================================="
echo -e "${NC}"

# 초기 검증 결과 구조 생성
cat > $VALIDATION_REPORT << 'EOF'
{
  "validation_timestamp": "",
  "environment": {
    "localstack_version": "",
    "keda_version": "",
    "kubernetes_version": ""
  },
  "quality_criteria": {
    "performance_target_sec": 5.0,
    "success_rate_target": 90,
    "min_test_count": 10
  },
  "validations": [],
  "overall_status": "PENDING",
  "recommendations": []
}
EOF

# 현재 시간 추가
jq ".validation_timestamp = \"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"" $VALIDATION_REPORT > temp.json && mv temp.json $VALIDATION_REPORT

add_validation() {
    local category=$1
    local test_name=$2
    local status=$3
    local message=$4
    local actual_value=${5:-""}
    local expected_value=${6:-""}
    
    local validation="{
        \"category\": \"$category\",
        \"test_name\": \"$test_name\",
        \"status\": \"$status\",
        \"message\": \"$message\",
        \"actual_value\": \"$actual_value\",
        \"expected_value\": \"$expected_value\",
        \"timestamp\": \"$(date -u +%Y-%m-%dT%H:%M:%SZ)\"
    }"
    
    jq ".validations += [$validation]" $VALIDATION_REPORT > temp.json && mv temp.json $VALIDATION_REPORT
}

add_recommendation() {
    local priority=$1  # HIGH, MEDIUM, LOW
    local category=$2
    local description=$3
    
    local recommendation="{
        \"priority\": \"$priority\",
        \"category\": \"$category\",
        \"description\": \"$description\"
    }"
    
    jq ".recommendations += [$recommendation]" $VALIDATION_REPORT > temp.json && mv temp.json $VALIDATION_REPORT
}

# Phase 1: 환경 정보 수집
log_step "Phase 1: 환경 정보 수집 및 검증"

log_validate "LocalStack 상태 확인..."
if curl -f -s "http://localhost:4566/_localstack/health" >/dev/null 2>&1; then
    LOCALSTACK_STATUS="RUNNING"
    LOCALSTACK_VERSION=$(curl -s "http://localhost:4566/_localstack/health" | jq -r '.version // "unknown"')
    log_success "LocalStack 실행 중 (버전: $LOCALSTACK_VERSION)"
    add_validation "environment" "localstack_health" "PASS" "LocalStack is running properly" "$LOCALSTACK_STATUS" "RUNNING"
else
    log_error "LocalStack가 실행되지 않음"
    add_validation "environment" "localstack_health" "FAIL" "LocalStack is not running" "STOPPED" "RUNNING"
    add_recommendation "HIGH" "environment" "LocalStack Pro를 시작하세요: docker-compose -f docker-compose.localstack.yml up -d"
fi

log_validate "Kubernetes 클러스터 연결 확인..."
if kubectl cluster-info >/dev/null 2>&1; then
    K8S_VERSION=$(kubectl version --client -o json 2>/dev/null | jq -r '.clientVersion.gitVersion // "unknown"')
    log_success "Kubernetes 연결됨 (버전: $K8S_VERSION)"
    add_validation "environment" "kubernetes_connection" "PASS" "Kubernetes cluster is accessible" "$K8S_VERSION" "accessible"
else
    log_error "Kubernetes 클러스터 연결 실패"
    add_validation "environment" "kubernetes_connection" "FAIL" "Cannot connect to Kubernetes cluster" "disconnected" "accessible"
    add_recommendation "HIGH" "environment" "EKS 클러스터를 생성하고 kubeconfig를 설정하세요"
fi

log_validate "KEDA 설치 상태 확인..."
if kubectl get pods -n keda -l app.kubernetes.io/name=keda-operator >/dev/null 2>&1; then
    KEDA_VERSION=$(kubectl get pods -n keda -l app.kubernetes.io/name=keda-operator -o jsonpath='{.items[0].spec.containers[0].image}' | grep -o 'v[0-9.]*' || echo "unknown")
    KEDA_PODS=$(kubectl get pods -n keda --no-headers | wc -l)
    log_success "KEDA 설치됨 (버전: $KEDA_VERSION, Pod: $KEDA_PODS개)"
    add_validation "environment" "keda_installation" "PASS" "KEDA is properly installed" "$KEDA_VERSION" "installed"
else
    log_error "KEDA가 설치되지 않음"
    add_validation "environment" "keda_installation" "FAIL" "KEDA is not installed" "missing" "installed"
    add_recommendation "HIGH" "environment" "KEDA를 설치하세요: helm install keda kedacore/keda --namespace keda --create-namespace"
fi

# 환경 정보를 리포트에 추가
jq ".environment.localstack_version = \"$LOCALSTACK_VERSION\" | .environment.keda_version = \"$KEDA_VERSION\" | .environment.kubernetes_version = \"$K8S_VERSION\"" $VALIDATION_REPORT > temp.json && mv temp.json $VALIDATION_REPORT

# Phase 2: 테스트 결과 분석
log_step "Phase 2: 테스트 결과 분석"

if [ ! -f "$RESULTS_FILE" ]; then
    log_error "테스트 결과 파일이 없습니다: $RESULTS_FILE"
    add_validation "test_results" "results_file_exists" "FAIL" "Test results file not found" "missing" "present"
    add_recommendation "HIGH" "testing" "먼저 HTTP 테스트를 실행하세요: ./localstack-keda-http-test.sh"
else
    log_validate "테스트 결과 파일 분석 중..."
    
    # 총 테스트 수
    TOTAL_TESTS=$(jq '.tests | length' $RESULTS_FILE)
    log_info "총 테스트 수: $TOTAL_TESTS개"
    
    if [ "$TOTAL_TESTS" -lt "$MIN_TEST_COUNT" ]; then
        add_validation "test_coverage" "sufficient_test_count" "FAIL" "Insufficient number of tests" "$TOTAL_TESTS" ">= $MIN_TEST_COUNT"
        add_recommendation "MEDIUM" "testing" "더 많은 테스트를 실행하여 신뢰성을 높이세요"
    else
        add_validation "test_coverage" "sufficient_test_count" "PASS" "Sufficient number of tests executed" "$TOTAL_TESTS" ">= $MIN_TEST_COUNT"
    fi
    
    # 성공 테스트 수
    PASSED_TESTS=$(jq '[.tests[] | select(.status == "PASSED")] | length' $RESULTS_FILE)
    FAILED_TESTS=$(jq '[.tests[] | select(.status == "FAILED")] | length' $RESULTS_FILE)
    SLOW_TESTS=$(jq '[.tests[] | select(.status == "SLOW")] | length' $RESULTS_FILE)
    
    log_info "성공한 테스트: $PASSED_TESTS개"
    log_info "실패한 테스트: $FAILED_TESTS개" 
    log_info "느린 테스트: $SLOW_TESTS개"
    
    # 성공률 계산
    if [ "$TOTAL_TESTS" -gt "0" ]; then
        SUCCESS_RATE=$(echo "scale=1; $PASSED_TESTS * 100 / $TOTAL_TESTS" | bc -l)
        log_info "전체 성공률: $SUCCESS_RATE%"
        
        if (( $(echo "$SUCCESS_RATE >= $SUCCESS_RATE_TARGET" | bc -l) )); then
            log_success "성공률 목표 달성: $SUCCESS_RATE% >= $SUCCESS_RATE_TARGET%"
            add_validation "test_quality" "success_rate" "PASS" "Success rate meets target" "$SUCCESS_RATE%" ">= $SUCCESS_RATE_TARGET%"
        else
            log_warning "성공률 목표 미달: $SUCCESS_RATE% < $SUCCESS_RATE_TARGET%"
            add_validation "test_quality" "success_rate" "FAIL" "Success rate below target" "$SUCCESS_RATE%" ">= $SUCCESS_RATE_TARGET%"
            add_recommendation "HIGH" "testing" "실패한 테스트들을 분석하고 문제를 해결하세요"
        fi
    fi
    
    # 실패한 테스트들 분석
    if [ "$FAILED_TESTS" -gt "0" ]; then
        log_warning "실패한 테스트 상세 분석:"
        jq -r '.tests[] | select(.status == "FAILED") | "  • " + .name + ": " + .details' $RESULTS_FILE
        add_recommendation "HIGH" "debugging" "실패한 테스트들을 개별적으로 디버깅하여 문제점을 파악하세요"
    fi
fi

# Phase 3: 성능 분석
log_step "Phase 3: 성능 분석"

if [ ! -f "$PERFORMANCE_LOG" ]; then
    log_warning "성능 로그 파일이 없습니다: $PERFORMANCE_LOG"
    add_validation "performance" "performance_log_exists" "FAIL" "Performance log file not found" "missing" "present"
else
    log_validate "성능 데이터 분석 중..."
    
    # 성능 데이터가 있는지 확인
    PERF_COUNT=$(tail -n +2 $PERFORMANCE_LOG | wc -l)
    if [ "$PERF_COUNT" -eq "0" ]; then
        log_warning "성능 데이터가 없습니다"
        add_validation "performance" "performance_data_available" "FAIL" "No performance data available" "0" "> 0"
    else
        log_info "성능 측정 데이터: $PERF_COUNT개"
        
        # 통계 계산
        AVG_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | awk '{sum+=$1; count++} END {if(count>0) print sum/count; else print 0}')
        MIN_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | sort -n | head -1)
        MAX_TIME=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | sort -n | tail -1)
        
        log_info "평균 복원 시간: ${AVG_TIME}초"
        log_info "최소 복원 시간: ${MIN_TIME}초"
        log_info "최대 복원 시간: ${MAX_TIME}초"
        
        # 성능 목표 달성 확인
        if (( $(echo "$AVG_TIME <= $PERFORMANCE_TARGET_SEC" | bc -l) )); then
            log_success "성능 목표 달성: 평균 ${AVG_TIME}초 <= $PERFORMANCE_TARGET_SEC초"
            add_validation "performance" "average_restoration_time" "PASS" "Average restoration time meets target" "${AVG_TIME}s" "<= ${PERFORMANCE_TARGET_SEC}s"
        else
            log_warning "성능 목표 미달: 평균 ${AVG_TIME}초 > $PERFORMANCE_TARGET_SEC초"
            add_validation "performance" "average_restoration_time" "FAIL" "Average restoration time exceeds target" "${AVG_TIME}s" "<= ${PERFORMANCE_TARGET_SEC}s"
            add_recommendation "MEDIUM" "performance" "성능 최적화가 필요합니다. KEDA 설정이나 리소스 할당을 검토하세요"
        fi
        
        # 성능 일관성 확인 (표준편차 계산)
        STDDEV=$(tail -n +2 $PERFORMANCE_LOG | cut -d',' -f2 | awk -v avg="$AVG_TIME" '{sum+=($1-avg)^2; count++} END {if(count>1) print sqrt(sum/(count-1)); else print 0}')
        log_info "성능 표준편차: ${STDDEV}초"
        
        if (( $(echo "$STDDEV <= 2.0" | bc -l) )); then
            log_success "성능 일관성 양호: 표준편차 ${STDDEV}초 <= 2.0초"
            add_validation "performance" "performance_consistency" "PASS" "Performance consistency is good" "${STDDEV}s" "<= 2.0s"
        else
            log_warning "성능 일관성 부족: 표준편차 ${STDDEV}초 > 2.0초"
            add_validation "performance" "performance_consistency" "WARN" "Performance consistency needs improvement" "${STDDEV}s" "<= 2.0s"
            add_recommendation "MEDIUM" "performance" "성능 변동성이 큽니다. 환경 안정성을 점검하세요"
        fi
    fi
fi

# Phase 4: KEDA 특화 기능 검증
log_step "Phase 4: KEDA 특화 기능 검증"

log_validate "HTTPScaledObject CRD 확인..."
if kubectl get crd httpscaledobjects.http.keda.sh >/dev/null 2>&1; then
    log_success "HTTPScaledObject CRD 설치됨"
    add_validation "keda_features" "httpscaledobject_crd" "PASS" "HTTPScaledObject CRD is available" "installed" "installed"
else
    log_error "HTTPScaledObject CRD 없음"
    add_validation "keda_features" "httpscaledobject_crd" "FAIL" "HTTPScaledObject CRD is missing" "missing" "installed"
    add_recommendation "HIGH" "keda" "KEDA HTTP Add-on을 설치하세요"
fi

log_validate "HTTP Interceptor 서비스 확인..."
if kubectl get svc -n keda keda-add-ons-http-interceptor-proxy >/dev/null 2>&1; then
    INTERCEPTOR_ENDPOINTS=$(kubectl get endpoints -n keda keda-add-ons-http-interceptor-proxy -o jsonpath='{.subsets[0].addresses}' | jq '. | length' 2>/dev/null || echo "0")
    log_success "HTTP Interceptor 서비스 존재 (엔드포인트: $INTERCEPTOR_ENDPOINTS개)"
    add_validation "keda_features" "http_interceptor_service" "PASS" "HTTP Interceptor service is running" "$INTERCEPTOR_ENDPOINTS endpoints" "available"
else
    log_error "HTTP Interceptor 서비스 없음"
    add_validation "keda_features" "http_interceptor_service" "FAIL" "HTTP Interceptor service is missing" "missing" "available"
    add_recommendation "HIGH" "keda" "KEDA HTTP Add-on Interceptor 서비스가 정상 실행되는지 확인하세요"
fi

# Phase 5: MCP 서버 기능 검증
log_step "Phase 5: MCP 서버 기능 검증"

if [ ! -f "./keda-mcp-server" ]; then
    log_error "KEDA MCP 서버 바이너리 없음"
    add_validation "mcp_server" "binary_exists" "FAIL" "MCP server binary is missing" "missing" "present"
    add_recommendation "HIGH" "build" "MCP 서버를 빌드하세요: go build -o keda-mcp-server ./cmd/server"
else
    log_validate "MCP 서버 도구 등록 확인..."
    
    MCP_TOOLS_RESPONSE=$(timeout 10s echo '{"method":"tools/list","params":{}}' | ./keda-mcp-server 2>/dev/null || echo '{"error":"timeout"}')
    
    if echo "$MCP_TOOLS_RESPONSE" | jq -e '.result.tools' >/dev/null 2>&1; then
        KEDA_TOOLS_COUNT=$(echo "$MCP_TOOLS_RESPONSE" | jq '[.result.tools[] | select(.name | startswith("keda"))] | length')
        log_success "MCP 서버 도구 등록됨 (KEDA 도구: $KEDA_TOOLS_COUNT개)"
        add_validation "mcp_server" "tools_registration" "PASS" "MCP tools are properly registered" "$KEDA_TOOLS_COUNT tools" ">= 4 tools"
        
        # 필수 도구들 확인
        for tool in "keda_apply" "keda_remove" "keda_install" "keda_status"; do
            if echo "$MCP_TOOLS_RESPONSE" | jq -e ".result.tools[] | select(.name == \"$tool\")" >/dev/null; then
                add_validation "mcp_server" "${tool}_tool" "PASS" "$tool tool is registered" "registered" "registered"
            else
                add_validation "mcp_server" "${tool}_tool" "FAIL" "$tool tool is missing" "missing" "registered"
                add_recommendation "MEDIUM" "mcp" "$tool 도구가 등록되지 않았습니다. 서버 코드를 확인하세요"
            fi
        done
    else
        log_error "MCP 서버 도구 등록 실패"
        add_validation "mcp_server" "tools_registration" "FAIL" "MCP server tools registration failed" "failed" "success"
        add_recommendation "HIGH" "mcp" "MCP 서버 연결 및 도구 등록을 확인하세요"
    fi
fi

# Phase 6: 종합 평가 및 최종 상태 결정
log_step "Phase 6: 종합 평가 및 최종 판정"

# 각 카테고리별 통과율 계산
TOTAL_VALIDATIONS=$(jq '.validations | length' $VALIDATION_REPORT)
PASSED_VALIDATIONS=$(jq '[.validations[] | select(.status == "PASS")] | length' $VALIDATION_REPORT)
FAILED_VALIDATIONS=$(jq '[.validations[] | select(.status == "FAIL")] | length' $VALIDATION_REPORT)
WARNED_VALIDATIONS=$(jq '[.validations[] | select(.status == "WARN")] | length' $VALIDATION_REPORT)

OVERALL_PASS_RATE=0
if [ "$TOTAL_VALIDATIONS" -gt "0" ]; then
    OVERALL_PASS_RATE=$(echo "scale=1; $PASSED_VALIDATIONS * 100 / $TOTAL_VALIDATIONS" | bc -l)
fi

log_info "검증 결과 요약:"
echo "  • 총 검증 항목: $TOTAL_VALIDATIONS개"
echo "  • 통과: $PASSED_VALIDATIONS개"
echo "  • 실패: $FAILED_VALIDATIONS개"
echo "  • 경고: $WARNED_VALIDATIONS개"
echo "  • 전체 통과율: $OVERALL_PASS_RATE%"

# 최종 상태 결정
OVERALL_STATUS="UNKNOWN"
if [ "$FAILED_VALIDATIONS" -eq "0" ] && (( $(echo "$OVERALL_PASS_RATE >= 90" | bc -l) )); then
    OVERALL_STATUS="EXCELLENT"
    log_success "품질 검증 결과: 우수 (EXCELLENT)"
elif [ "$FAILED_VALIDATIONS" -le "2" ] && (( $(echo "$OVERALL_PASS_RATE >= 80" | bc -l) )); then
    OVERALL_STATUS="GOOD"
    log_success "품질 검증 결과: 양호 (GOOD)"
elif (( $(echo "$OVERALL_PASS_RATE >= 60" | bc -l) )); then
    OVERALL_STATUS="ACCEPTABLE"
    log_warning "품질 검증 결과: 수용 가능 (ACCEPTABLE)"
else
    OVERALL_STATUS="POOR"
    log_error "품질 검증 결과: 불량 (POOR)"
fi

# 최종 상태를 리포트에 업데이트
jq ".overall_status = \"$OVERALL_STATUS\" | .summary.total_validations = $TOTAL_VALIDATIONS | .summary.passed_validations = $PASSED_VALIDATIONS | .summary.failed_validations = $FAILED_VALIDATIONS | .summary.overall_pass_rate = $OVERALL_PASS_RATE" $VALIDATION_REPORT > temp.json && mv temp.json $VALIDATION_REPORT

echo ""
echo -e "${CYAN}📊 검증 완료 - 상세 리포트${NC}"
echo "=================================="

# 카테고리별 결과 요약
for category in "environment" "test_results" "test_coverage" "test_quality" "performance" "keda_features" "mcp_server"; do
    cat_total=$(jq "[.validations[] | select(.category == \"$category\")] | length" $VALIDATION_REPORT)
    cat_passed=$(jq "[.validations[] | select(.category == \"$category\" and .status == \"PASS\")] | length" $VALIDATION_REPORT)
    
    if [ "$cat_total" -gt "0" ]; then
        cat_rate=$(echo "scale=1; $cat_passed * 100 / $cat_total" | bc -l)
        echo "  📂 $category: $cat_passed/$cat_total (${cat_rate}%)"
    fi
done

echo ""
echo -e "${BLUE}💡 개선 권장사항:${NC}"
HIGH_PRIORITY_COUNT=$(jq '[.recommendations[] | select(.priority == "HIGH")] | length' $VALIDATION_REPORT)
MEDIUM_PRIORITY_COUNT=$(jq '[.recommendations[] | select(.priority == "MEDIUM")] | length' $VALIDATION_REPORT)
LOW_PRIORITY_COUNT=$(jq '[.recommendations[] | select(.priority == "LOW")] | length' $VALIDATION_REPORT)

if [ "$HIGH_PRIORITY_COUNT" -gt "0" ]; then
    echo -e "${RED}🔴 높은 우선순위 ($HIGH_PRIORITY_COUNT개):${NC}"
    jq -r '.recommendations[] | select(.priority == "HIGH") | "  • " + .description' $VALIDATION_REPORT
fi

if [ "$MEDIUM_PRIORITY_COUNT" -gt "0" ]; then
    echo -e "${YELLOW}🟡 중간 우선순위 ($MEDIUM_PRIORITY_COUNT개):${NC}"
    jq -r '.recommendations[] | select(.priority == "MEDIUM") | "  • " + .description' $VALIDATION_REPORT
fi

if [ "$LOW_PRIORITY_COUNT" -gt "0" ]; then
    echo -e "${BLUE}🔵 낮은 우선순위 ($LOW_PRIORITY_COUNT개):${NC}"
    jq -r '.recommendations[] | select(.priority == "LOW") | "  • " + .description' $VALIDATION_REPORT
fi

echo ""
echo -e "${BLUE}📁 생성된 파일들:${NC}"
echo "  • 종합 검증 리포트: $VALIDATION_REPORT"
[ -f "$RESULTS_FILE" ] && echo "  • 테스트 결과: $RESULTS_FILE"
[ -f "$PERFORMANCE_LOG" ] && echo "  • 성능 로그: $PERFORMANCE_LOG"

echo ""
case $OVERALL_STATUS in
    "EXCELLENT")
        echo -e "${GREEN}🎉 축하합니다! KEDA HTTP 복원 기능이 모든 품질 기준을 만족합니다.${NC}"
        exit 0
        ;;
    "GOOD")
        echo -e "${GREEN}✅ KEDA HTTP 복원 기능이 대부분의 품질 기준을 만족합니다.${NC}"
        exit 0
        ;;
    "ACCEPTABLE")
        echo -e "${YELLOW}⚠️  KEDA HTTP 복원 기능이 기본적인 품질 기준을 만족하지만 개선이 필요합니다.${NC}"
        exit 1
        ;;
    *)
        echo -e "${RED}❌ KEDA HTTP 복원 기능의 품질이 기준에 미달합니다. 문제 해결이 필요합니다.${NC}"
        exit 2
        ;;
esac