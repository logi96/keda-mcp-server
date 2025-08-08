#!/bin/bash
# localstack-keda-setup.sh - LocalStack Pro EKS + KEDA 테스트 환경 자동 구성
# KEDA MCP HTTP 복원 기능 품질 테스트를 위한 완전 자동화 스크립트

set -e

# 색상 정의
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
PURPLE='\033[0;35m'
CYAN='\033[0;36m'
NC='\033[0m' # No Color

# 로깅 함수들
log_info() { echo -e "${BLUE}ℹ️  $1${NC}"; }
log_success() { echo -e "${GREEN}✅ $1${NC}"; }
log_warning() { echo -e "${YELLOW}⚠️  $1${NC}"; }
log_error() { echo -e "${RED}❌ $1${NC}"; }
log_step() { echo -e "${PURPLE}🔥 $1${NC}"; }

# 변수 설정
CLUSTER_NAME="keda-test"
REGION="us-east-1"
NAMESPACE="default"
KEDA_NAMESPACE="keda"
LOCALSTACK_ENDPOINT="http://localhost:4566"

echo -e "${CYAN}"
echo "🧪 KEDA MCP HTTP 복원 기능 - LocalStack Pro 테스트 환경"
echo "================================================================"
echo -e "${NC}"

# Phase 1: 환경 검증 및 준비
log_step "Phase 1: 환경 검증 및 준비 (5분)"

log_info "필수 도구 확인..."
for tool in docker docker-compose kubectl helm jq curl; do
    if command -v $tool >/dev/null 2>&1; then
        log_success "$tool 설치됨"
    else
        log_error "$tool 필요 - 설치하세요"
        exit 1
    fi
done

# Docker 상태 확인
if ! docker info >/dev/null 2>&1; then
    log_error "Docker가 실행되지 않았습니다"
    exit 1
fi
log_success "Docker 실행 중"

# Phase 2: LocalStack Pro 시작
log_step "Phase 2: LocalStack Pro 환경 시작 (3분)"

log_info "기존 LocalStack 컨테이너 정리..."
docker-compose -f docker-compose.localstack.yml down --remove-orphans 2>/dev/null || true

log_info "LocalStack Pro 시작 중..."
docker-compose -f docker-compose.localstack.yml up -d

log_info "LocalStack Pro 초기화 대기 (60초)..."
sleep 60

# LocalStack 상태 확인
log_info "LocalStack 상태 확인..."
for i in {1..30}; do
    if curl -f -s "$LOCALSTACK_ENDPOINT/_localstack/health" >/dev/null 2>&1; then
        log_success "LocalStack Pro 정상 실행 중"
        break
    fi
    if [ $i -eq 30 ]; then
        log_error "LocalStack Pro 시작 실패"
        docker-compose -f docker-compose.localstack.yml logs localstack
        exit 1
    fi
    sleep 2
done

# AWS CLI 설정
export AWS_ACCESS_KEY_ID=test
export AWS_SECRET_ACCESS_KEY=test  
export AWS_DEFAULT_REGION=$REGION
export AWS_ENDPOINT_URL=$LOCALSTACK_ENDPOINT

log_info "AWS CLI 설정 확인..."
awslocal sts get-caller-identity || {
    log_error "AWS CLI 설정 실패"
    exit 1
}
log_success "AWS CLI 설정 완료"

# Phase 3: EKS 클러스터 생성
log_step "Phase 3: EKS 클러스터 생성 (5분)"

log_info "EKS 클러스터 '$CLUSTER_NAME' 생성 중..."

# EKS 클러스터 생성
awslocal eks create-cluster \
    --name $CLUSTER_NAME \
    --version 1.28 \
    --role-arn arn:aws:iam::000000000000:role/eks-service-role \
    --resources-vpc-config subnetIds=subnet-12345,securityGroupIds=sg-12345 \
    --region $REGION || {
    
    log_warning "EKS 클러스터 생성 오류 - IAM 역할 생성 중..."
    
    # IAM 역할 생성
    awslocal iam create-role \
        --role-name eks-service-role \
        --assume-role-policy-document '{
            "Version": "2012-10-17",
            "Statement": [{
                "Effect": "Allow",
                "Principal": {"Service": "eks.amazonaws.com"},
                "Action": "sts:AssumeRole"
            }]
        }' || true
        
    # 다시 클러스터 생성 시도
    awslocal eks create-cluster \
        --name $CLUSTER_NAME \
        --version 1.28 \
        --role-arn arn:aws:iam::000000000000:role/eks-service-role \
        --resources-vpc-config subnetIds=subnet-12345,securityGroupIds=sg-12345 \
        --region $REGION
}

log_info "EKS 클러스터 상태 확인 대기..."
for i in {1..30}; do
    STATUS=$(awslocal eks describe-cluster --name $CLUSTER_NAME --query 'cluster.status' --output text 2>/dev/null || echo "UNKNOWN")
    
    if [ "$STATUS" = "ACTIVE" ]; then
        log_success "EKS 클러스터 생성 완료"
        break
    elif [ "$STATUS" = "FAILED" ]; then
        log_error "EKS 클러스터 생성 실패"
        exit 1
    fi
    
    log_info "클러스터 상태: $STATUS (대기 중... $i/30)"
    sleep 10
done

# kubeconfig 업데이트
log_info "kubeconfig 설정 중..."
awslocal eks update-kubeconfig --name $CLUSTER_NAME --region $REGION

# kubectl 연결 확인
log_info "Kubernetes 연결 확인..."
for i in {1..20}; do
    if kubectl cluster-info >/dev/null 2>&1; then
        log_success "Kubernetes 클러스터 연결 성공"
        break
    fi
    if [ $i -eq 20 ]; then
        log_error "Kubernetes 클러스터 연결 실패"
        kubectl cluster-info
        exit 1
    fi
    sleep 3
done

# Phase 4: KEDA MCP 서버 빌드
log_step "Phase 4: KEDA MCP 서버 빌드 (2분)"

log_info "KEDA MCP 서버 빌드 중..."
if [ ! -f "./keda-mcp-server" ]; then
    GOWORK=off go build -o keda-mcp-server ./cmd/server || {
        log_error "KEDA MCP 서버 빌드 실패"
        exit 1
    }
fi
log_success "KEDA MCP 서버 빌드 완료"

# MCP 서버 기본 테스트
log_info "MCP 서버 기본 동작 확인..."
timeout 5s echo '{"method":"tools/list","params":{}}' | ./keda-mcp-server >/dev/null 2>&1 || {
    log_warning "MCP 서버 K8s 연결 오류 (예상됨 - 계속 진행)"
}

# Phase 5: KEDA 설치
log_step "Phase 5: KEDA + HTTP Add-on 설치 (5분)"

log_info "Helm 리포지토리 추가..."
helm repo add kedacore https://kedacore.github.io/charts
helm repo update

log_info "KEDA namespace 생성..."
kubectl create namespace $KEDA_NAMESPACE --dry-run=client -o yaml | kubectl apply -f -

log_info "KEDA Core 설치 중..."
helm upgrade --install keda kedacore/keda \
    --namespace $KEDA_NAMESPACE \
    --set image.keda.tag=2.16.0 \
    --set image.metricsApiServer.tag=2.16.0 \
    --set image.webhooks.tag=2.16.0 \
    --wait --timeout=300s || {
    log_error "KEDA Core 설치 실패"
    kubectl get events -n $KEDA_NAMESPACE --sort-by='.lastTimestamp'
    exit 1
}
log_success "KEDA Core 설치 완료"

log_info "KEDA HTTP Add-on 설치 중..."
helm upgrade --install keda-add-ons-http kedacore/keda-add-ons-http \
    --namespace $KEDA_NAMESPACE \
    --set images.tag=0.9.0 \
    --wait --timeout=300s || {
    log_error "KEDA HTTP Add-on 설치 실패"
    kubectl get events -n $KEDA_NAMESPACE --sort-by='.lastTimestamp'
    exit 1
}
log_success "KEDA HTTP Add-on 설치 완료"

# Phase 6: 설치 검증
log_step "Phase 6: 설치 상태 검증 (2분)"

log_info "KEDA 구성 요소 상태 확인..."
kubectl get pods -n $KEDA_NAMESPACE

log_info "KEDA Operator 준비 상태 대기..."
kubectl wait --for=condition=Ready pod -l app.kubernetes.io/name=keda-operator -n $KEDA_NAMESPACE --timeout=120s

log_info "HTTP Add-on Interceptor 준비 상태 대기..."
kubectl wait --for=condition=Ready pod -l app.kubernetes.io/name=keda-add-ons-http-interceptor -n $KEDA_NAMESPACE --timeout=120s

log_info "KEDA CRD 확인..."
kubectl get crd | grep keda || {
    log_error "KEDA CRD가 설치되지 않았습니다"
    exit 1
}
log_success "KEDA CRD 설치 확인"

log_info "HTTPScaledObjects CRD 확인..."
kubectl get crd httpscaledobjects.http.keda.sh || {
    log_error "HTTPScaledObjects CRD가 설치되지 않았습니다"
    exit 1
}
log_success "HTTPScaledObjects CRD 설치 확인"

# Phase 7: 최종 환경 검증
log_step "Phase 7: 최종 환경 검증 (1분)"

log_info "MCP 서버 KEDA 상태 확인..."
echo '{"method":"tools/call","params":{"name":"keda_status","arguments":{}}}' | timeout 30s ./keda-mcp-server | jq .

# 환경 정보 출력
echo
echo -e "${GREEN}🎉 LocalStack Pro KEDA 테스트 환경 구성 완료!${NC}"
echo "=================================================================="
echo -e "${BLUE}환경 정보:${NC}"
echo "  • LocalStack Pro: http://localhost:4566"
echo "  • EKS 클러스터: $CLUSTER_NAME"
echo "  • KEDA 버전: 2.16.0" 
echo "  • HTTP Add-on 버전: 0.9.0"
echo "  • Kubernetes 버전: 1.28"
echo ""
echo -e "${BLUE}다음 단계:${NC}"
echo "  1. 테스트 애플리케이션 배포: kubectl apply -f test-app.yaml"
echo "  2. HTTP 복원 테스트 실행: ./localstack-keda-http-test.sh"
echo "  3. 품질 검증 도구 실행: ./localstack-keda-validation.sh"
echo ""
echo -e "${YELLOW}유용한 명령어:${NC}"
echo "  • KEDA 상태: kubectl get pods -n $KEDA_NAMESPACE"
echo "  • 클러스터 정보: kubectl cluster-info"
echo "  • MCP 도구 목록: echo '{\"method\":\"tools/list\",\"params\":{}}' | ./keda-mcp-server"
echo ""

# 성공 상태 파일 생성
touch .localstack-keda-ready

log_success "테스트 환경 준비 완료!"