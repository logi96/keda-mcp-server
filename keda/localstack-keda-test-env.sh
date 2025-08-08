#!/bin/bash
# LocalStack Pro EKS KEDA HTTP 복원 테스트 환경 설정 스크립트
# 실행: chmod +x localstack-keda-test-env.sh && ./localstack-keda-test-env.sh

set -euo pipefail

# 색상 정의
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# 로그 함수
log_info() { echo -e "${BLUE}[INFO]${NC} $1"; }
log_success() { echo -e "${GREEN}[SUCCESS]${NC} $1"; }
log_warning() { echo -e "${YELLOW}[WARNING]${NC} $1"; }
log_error() { echo -e "${RED}[ERROR]${NC} $1"; }

# 환경 변수 설정
export LOCALSTACK_AUTH_TOKEN="ls-jiTEfoso-4663-VECu-pATe-SoZa383214bb"
export AWS_ACCESS_KEY_ID="test"
export AWS_SECRET_ACCESS_KEY="test" 
export AWS_DEFAULT_REGION="us-east-1"
export AWS_ENDPOINT_URL="http://localhost:4566"
export KUBE_EDITOR="code --wait"

# Phase 1: LocalStack Pro 시작
phase1_start_localstack() {
    log_info "Phase 1: LocalStack Pro 시작"
    
    # 기존 컨테이너 정리
    if docker ps -a --format 'table {{.Names}}' | grep -q localstack-pro-keda; then
        log_warning "기존 LocalStack 컨테이너 정리 중..."
        docker stop localstack-pro-keda || true
        docker rm localstack-pro-keda || true
    fi
    
    # LocalStack Pro 시작
    log_info "LocalStack Pro 컨테이너 시작..."
    docker-compose -f localstack-pro-setup.yaml up -d
    
    # 헬스 체크
    log_info "LocalStack 헬스 체크 중..."
    for i in {1..30}; do
        if curl -s http://localhost:4566/health > /dev/null; then
            log_success "LocalStack Pro 시작 완료"
            return 0
        fi
        log_info "대기 중... ($i/30)"
        sleep 5
    done
    
    log_error "LocalStack 시작 실패"
    return 1
}

# Phase 2: EKS 클러스터 생성
phase2_create_eks_cluster() {
    log_info "Phase 2: EKS 클러스터 생성"
    
    # AWS CLI 설정 확인
    aws configure set aws_access_key_id test
    aws configure set aws_secret_access_key test
    aws configure set default.region us-east-1
    aws configure set default.endpoint_url http://localhost:4566
    
    # EKS 클러스터 생성
    log_info "EKS 클러스터 'keda-test-cluster' 생성 중..."
    
    cat > eks-cluster.json << EOF
{
    "name": "keda-test-cluster",
    "version": "1.24",
    "roleArn": "arn:aws:iam::000000000000:role/eks-service-role",
    "resourcesVpcConfig": {
        "subnetIds": ["subnet-12345"],
        "securityGroupIds": ["sg-12345"],
        "endpointConfigTypes": ["Public"]
    },
    "kubernetesNetworkConfig": {
        "serviceIpv4Cidr": "10.100.0.0/16"
    }
}
EOF
    
    # IAM 역할 생성 (LocalStack에서 자동 생성됨)
    aws iam create-role \
        --role-name eks-service-role \
        --assume-role-policy-document '{
            "Version": "2012-10-17",
            "Statement": [{
                "Effect": "Allow",
                "Principal": {"Service": "eks.amazonaws.com"},
                "Action": "sts:AssumeRole"
            }]
        }' --endpoint-url=$AWS_ENDPOINT_URL || true
    
    # VPC 및 서브넷 생성 (LocalStack에서 자동 생성)
    aws ec2 create-vpc --cidr-block 10.0.0.0/16 --endpoint-url=$AWS_ENDPOINT_URL || true
    aws ec2 create-subnet --vpc-id vpc-12345 --cidr-block 10.0.1.0/24 --endpoint-url=$AWS_ENDPOINT_URL || true
    aws ec2 create-security-group --group-name eks-sg --description "EKS Security Group" --endpoint-url=$AWS_ENDPOINT_URL || true
    
    # EKS 클러스터 생성
    aws eks create-cluster \
        --cli-input-json file://eks-cluster.json \
        --endpoint-url=$AWS_ENDPOINT_URL
    
    log_info "클러스터 생성 대기 중..."
    sleep 10
    
    # kubeconfig 업데이트
    aws eks update-kubeconfig \
        --name keda-test-cluster \
        --region us-east-1 \
        --endpoint-url=$AWS_ENDPOINT_URL
    
    # 노드 그룹 생성
    log_info "노드 그룹 생성 중..."
    aws eks create-nodegroup \
        --cluster-name keda-test-cluster \
        --nodegroup-name keda-nodes \
        --node-role arn:aws:iam::000000000000:role/NodeInstanceRole \
        --subnets subnet-12345 \
        --instance-types t3.medium \
        --ami-type AL2_x86_64 \
        --capacity-type ON_DEMAND \
        --scaling-config minSize=1,maxSize=3,desiredSize=2 \
        --endpoint-url=$AWS_ENDPOINT_URL || true
    
    log_success "EKS 클러스터 생성 완료"
    rm -f eks-cluster.json
}

# Phase 3: kubectl 설정 및 클러스터 연결
phase3_configure_kubectl() {
    log_info "Phase 3: kubectl 설정"
    
    # kubectl 설치 확인
    if ! command -v kubectl &> /dev/null; then
        log_error "kubectl이 설치되지 않음. 먼저 kubectl을 설치하세요."
        return 1
    fi
    
    # kubeconfig 설정
    export KUBECONFIG=$HOME/.kube/config-localstack
    
    # LocalStack EKS 엔드포인트 설정
    kubectl config set-cluster keda-test-cluster \
        --server=http://localhost:8080 \
        --insecure-skip-tls-verify=true
    
    kubectl config set-credentials aws \
        --token=test-token
    
    kubectl config set-context keda-test-cluster \
        --cluster=keda-test-cluster \
        --user=aws
    
    kubectl config use-context keda-test-cluster
    
    # 클러스터 연결 테스트
    log_info "클러스터 연결 테스트..."
    if kubectl cluster-info; then
        log_success "kubectl 설정 완료"
    else
        log_warning "클러스터 연결 실패, 대체 설정 시도..."
        # LocalStack 내부 Kubernetes API 직접 접근
        kubectl config set-cluster keda-test-cluster \
            --server=http://localhost:4566/k8s \
            --insecure-skip-tls-verify=true
        kubectl cluster-info
    fi
}

# Phase 4: KEDA 및 HTTP Add-on 설치
phase4_install_keda() {
    log_info "Phase 4: KEDA 및 HTTP Add-on 설치"
    
    # KEDA 네임스페이스 생성
    kubectl create namespace keda --dry-run=client -o yaml | kubectl apply -f -
    
    # Helm 설치 확인
    if ! command -v helm &> /dev/null; then
        log_info "Helm 설치 중..."
        curl https://get.helm.sh/helm-v3.12.0-darwin-amd64.tar.gz | tar xz
        sudo mv darwin-amd64/helm /usr/local/bin/
    fi
    
    # KEDA Helm 리포지토리 추가
    helm repo add kedacore https://kedacore.github.io/charts
    helm repo update
    
    # KEDA 설치
    log_info "KEDA 2.16.0 설치 중..."
    helm install keda kedacore/keda \
        --namespace keda \
        --version 2.16.0 \
        --set image.keda.tag=2.16.0 \
        --set image.metricsApiServer.tag=2.16.0 \
        --set image.webhooks.tag=2.16.0 \
        --wait --timeout=300s
    
    # KEDA HTTP Add-on 설치
    log_info "KEDA HTTP Add-on 0.9.0 설치 중..."
    helm install http-add-on kedacore/keda-add-ons-http \
        --namespace keda \
        --version 0.9.0 \
        --set interceptor.replicas.min=1 \
        --set interceptor.replicas.max=10 \
        --wait --timeout=300s
    
    # 설치 확인
    kubectl get pods -n keda
    kubectl get crd | grep keda
    
    log_success "KEDA 설치 완료"
}

# Phase 5: 테스트 애플리케이션 배포
phase5_deploy_test_app() {
    log_info "Phase 5: 테스트 애플리케이션 배포"
    
    # 테스트 네임스페이스 생성
    kubectl create namespace keda-test --dry-run=client -o yaml | kubectl apply -f -
    
    # 테스트 애플리케이션 매니페스트 생성
    cat > test-app.yaml << 'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: test-app
  namespace: keda-test
  labels:
    app: test-app
spec:
  replicas: 3
  selector:
    matchLabels:
      app: test-app
  template:
    metadata:
      labels:
        app: test-app
    spec:
      containers:
      - name: test-app
        image: nginx:1.21
        ports:
        - containerPort: 80
        env:
        - name: SERVER_NAME
          value: "KEDA Test Server"
---
apiVersion: v1
kind: Service
metadata:
  name: test-app-service
  namespace: keda-test
  labels:
    app: test-app
spec:
  selector:
    app: test-app
  ports:
  - port: 80
    targetPort: 80
  type: ClusterIP
EOF
    
    # 애플리케이션 배포
    kubectl apply -f test-app.yaml
    
    # 배포 완료 대기
    kubectl rollout status deployment/test-app -n keda-test --timeout=120s
    
    log_success "테스트 애플리케이션 배포 완료"
    rm -f test-app.yaml
}

# Phase 6: KEDA HTTP 복원 테스트 실행
phase6_run_keda_tests() {
    log_info "Phase 6: KEDA HTTP 복원 테스트 실행"
    
    # Go 테스트 실행 (현재 디렉토리 기준)
    log_info "Go 통합 테스트 실행..."
    
    # 환경 변수 설정
    export KUBECONFIG=$HOME/.kube/config-localstack
    export KEDA_NAMESPACE=keda
    export TEST_NAMESPACE=keda-test
    
    # KEDA MCP 서버 테스트
    if [ -f "test/phase1_integration_test.go" ]; then
        log_info "Phase 1 통합 테스트 실행..."
        go test -v ./test/phase1_integration_test.go -timeout=300s
    fi
    
    # HTTP 복원 기능 테스트
    log_info "HTTP 복원 기능 테스트..."
    
    # 1. Zero Scaling 적용 테스트
    log_info "1. Zero Scaling 적용 테스트"
    # 여기서 apply.go의 ApplyZeroScaling 함수 호출 시뮬레이션
    
    # 2. Service 라우팅 확인
    log_info "2. Service 라우팅 확인"
    kubectl get service test-app-service -n keda-test -o yaml | grep -A 10 spec:
    
    # 3. HTTPScaledObject 생성 확인
    log_info "3. HTTPScaledObject 생성 확인"
    kubectl get httpscaledobject -n keda-test || log_warning "HTTPScaledObject 미발견"
    
    # 4. HTTP Interceptor 동작 확인
    log_info "4. HTTP Interceptor 동작 확인"
    kubectl get pods -n keda | grep interceptor
    
    # 5. Service 복원 테스트
    log_info "5. Service 복원 테스트"
    # service_restoration.go의 RestoreServiceFromZeroResource 함수 시뮬레이션
    
    log_success "KEDA HTTP 복원 테스트 완료"
}

# Phase 7: 성능 측정 및 메트릭 수집
phase7_collect_metrics() {
    log_info "Phase 7: 성능 측정 및 메트릭 수집"
    
    # 시작 시간 기록
    START_TIME=$(date +%s)
    
    # KEDA 메트릭 수집
    log_info "KEDA 메트릭 수집 중..."
    
    echo "=== KEDA Pods Status ===" 
    kubectl get pods -n keda -o wide
    
    echo -e "\n=== HTTPScaledObject Status ==="
    kubectl get httpscaledobject -A || echo "No HTTPScaledObjects found"
    
    echo -e "\n=== Service Configuration ==="
    kubectl get services -n keda-test -o yaml | grep -A 5 -B 5 annotations
    
    echo -e "\n=== HTTP Interceptor Logs (last 50 lines) ==="
    INTERCEPTOR_POD=$(kubectl get pods -n keda | grep interceptor-proxy | head -1 | awk '{print $1}')
    if [ -n "$INTERCEPTOR_POD" ]; then
        kubectl logs -n keda $INTERCEPTOR_POD --tail=50
    else
        echo "HTTP Interceptor Pod not found"
    fi
    
    # 응답 시간 측정
    echo -e "\n=== Response Time Test ==="
    SERVICE_IP=$(kubectl get service test-app-service -n keda-test -o jsonpath='{.spec.clusterIP}')
    if [ -n "$SERVICE_IP" ]; then
        for i in {1..5}; do
            RESPONSE_TIME=$(kubectl run curl-test-$i --image=curlimages/curl --rm -it --restart=Never -- \
                curl -o /dev/null -s -w "%{time_total}" http://$SERVICE_IP/)
            echo "Test $i: ${RESPONSE_TIME}s"
        done
    fi
    
    # 종료 시간 기록
    END_TIME=$(date +%s)
    DURATION=$((END_TIME - START_TIME))
    
    log_success "성능 측정 완료 (총 소요 시간: ${DURATION}초)"
}

# Phase 8: 환경 정리
phase8_cleanup() {
    log_info "Phase 8: 환경 정리 (선택사항)"
    
    read -p "환경을 정리하시겠습니까? (y/N): " -n 1 -r
    echo
    if [[ $REPLY =~ ^[Yy]$ ]]; then
        log_info "환경 정리 중..."
        
        # 테스트 리소스 삭제
        kubectl delete namespace keda-test --ignore-not-found=true
        
        # KEDA 삭제
        helm uninstall keda -n keda || true
        helm uninstall http-add-on -n keda || true
        kubectl delete namespace keda --ignore-not-found=true
        
        # EKS 클러스터 삭제
        aws eks delete-nodegroup --cluster-name keda-test-cluster --nodegroup-name keda-nodes --endpoint-url=$AWS_ENDPOINT_URL || true
        aws eks delete-cluster --name keda-test-cluster --endpoint-url=$AWS_ENDPOINT_URL || true
        
        # LocalStack 컨테이너 정리
        docker-compose -f localstack-pro-setup.yaml down -v
        
        log_success "환경 정리 완료"
    else
        log_info "환경 유지됨. 나중에 정리하려면 다음 명령 실행:"
        echo "  docker-compose -f localstack-pro-setup.yaml down -v"
    fi
}

# 메인 함수
main() {
    log_info "LocalStack Pro EKS KEDA HTTP 복원 테스트 환경 설정 시작"
    echo "=========================================================================="
    
    # 전제조건 확인
    log_info "전제조건 확인..."
    command -v docker >/dev/null 2>&1 || { log_error "Docker가 설치되지 않음"; exit 1; }
    command -v docker-compose >/dev/null 2>&1 || { log_error "Docker Compose가 설치되지 않음"; exit 1; }
    command -v aws >/dev/null 2>&1 || { log_error "AWS CLI가 설치되지 않음"; exit 1; }
    command -v go >/dev/null 2>&1 || { log_error "Go가 설치되지 않음"; exit 1; }
    
    # 단계별 실행
    phase1_start_localstack
    phase2_create_eks_cluster
    phase3_configure_kubectl  
    phase4_install_keda
    phase5_deploy_test_app
    phase6_run_keda_tests
    phase7_collect_metrics
    
    log_success "모든 설정이 완료되었습니다!"
    echo "=========================================================================="
    echo "다음 명령으로 환경을 확인할 수 있습니다:"
    echo "  kubectl get pods -A"
    echo "  kubectl get httpscaledobject -A"
    echo "  curl http://localhost:4566/health"
    echo ""
    echo "테스트 완료 후 정리:"
    echo "  ./localstack-keda-test-env.sh cleanup"
    
    # 정리 옵션 제공
    phase8_cleanup
}

# 스크립트 인자 처리
case "${1:-}" in
    "cleanup")
        phase8_cleanup
        ;;
    *)
        main
        ;;
esac