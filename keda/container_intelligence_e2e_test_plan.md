# Container Intelligence E2E 테스트 100% 달성 계획

## 🎯 테스트 목표 및 성공 기준

**PLAN**: 10가지 서버 타입 감지 정확도 검증 → 성능 영향 분석 → 실제 K8s 환경 검증 → Graceful termination 완전성 테스트

**GOAL**: Container Intelligence E2E 테스트 100% 달성 (감지 정확도 >95%, 처리 시간 <1ms, Zero 실패율)

**METRIC**: 
- 10가지 서버 타입별 False positive/negative <5%
- Webhook 처리 시간 <1ms 
- CPU/Memory 사용량 <10% 증가
- 실제 워크로드 안정성 99.9%

## 📋 1. 10가지 서버 타입 감지 정확도 검증

### 1.1 기본 감지 테스트 (Unit Test Level)
```bash
# 현재 구현된 기본 테스트 실행
cd /Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda
go test ./internal/webhook -v -run TestContainerIntelligence

# 특정 서버 타입별 개별 테스트
go test ./internal/webhook -v -run TestSpecificServerTypes
```

**검증 대상**: 25개 이미지 패턴 (현재 구현)
- **Nginx**: nginx, nginx:latest, nginx:alpine
- **Apache**: apache, httpd, httpd:2.4
- **Tomcat**: tomcat, jetty
- **NodeJS**: node:, nodejs:, node-alpine
- **Python**: python:, django, flask, fastapi
- **PHP**: php:, laravel, symfony, wordpress  
- **Go**: golang:, go:, gin-, echo-
- **JVM**: java:, openjdk:, spring-boot
- **Database**: mysql:, postgres:, mongo:, redis:, elasticsearch:
- **MessageQueue**: rabbitmq:, kafka:, nats:, activemq:

### 1.2 확장 감지 테스트 (Extended Pattern Test)
```bash
# 추가 패턴 테스트용 이미지 (100개 이미지 패턴)
# - 각 서버 타입별 10개 변형 이미지
# - False positive 유발 가능성 있는 이미지
# - 실제 프로덕션에서 사용되는 이미지
```

**False Positive/Negative 분석**:
- **Conflict Cases**: `nginx-php`, `apache-tomcat`, `node-python` 등 복합 이미지
- **Ambiguous Cases**: `ubuntu:latest`, `alpine:latest` 등 기본 이미지
- **Edge Cases**: 커스텀 빌드 이미지, 멀티스테이지 빌드

### 1.3 정확도 측정 프레임워크
```go
type AccuracyMetrics struct {
    TotalTests        int     `json:"total_tests"`
    SuccessCount      int     `json:"success_count"`
    AccuracyRate      float64 `json:"accuracy_rate"`
    FalsePositiveRate float64 `json:"false_positive_rate"`
    FalseNegativeRate float64 `json:"false_negative_rate"`
    ByServerType      map[string]ServerTypeMetrics `json:"by_server_type"`
}

type ServerTypeMetrics struct {
    ExpectedCount     int     `json:"expected_count"`
    DetectedCount     int     `json:"detected_count"`
    CorrectCount      int     `json:"correct_count"`
    Precision         float64 `json:"precision"`
    Recall            float64 `json:"recall"`
    F1Score          float64 `json:"f1_score"`
}
```

## 📊 2. 성능 영향 분석

### 2.1 Webhook 처리 시간 측정
```bash
# 벤치마크 테스트 실행
go test ./internal/webhook -bench=BenchmarkContainerDetection -benchmem

# 목표: <1ms 처리시간 달성
# 현재 예상: ~0.1ms (문자열 패턴 매칭)
```

**측정 항목**:
- **감지 시간**: 이미지 패턴 매칭 평균 시간
- **메모리 할당**: GC 압박 최소화
- **CPU 사용률**: 피크 시간 측정
- **동시성**: 동시 요청 처리 성능

### 2.2 Webhook 서버 부하 테스트
```bash
# 대량 파드 생성 시뮬레이션
kubectl apply -f load-test-pods.yaml  # 1000개 파드 동시 생성
```

**성능 기준**:
- **처리량**: 1000 req/sec
- **응답시간**: P95 < 1ms, P99 < 2ms
- **메모리 사용량**: <100MB 추가 사용
- **CPU 사용률**: <10% 추가 사용

### 2.3 API 서버 부하 영향 평가
```bash
# API 서버 메트릭 모니터링
kubectl top nodes
kubectl top pods -n keda-system

# API Server 지연시간 측정  
kubectl get events --sort-by='.lastTimestamp' | tail -20
```

## 🚀 3. 실제 K8s 환경 검증

### 3.1 다양한 워크로드 패턴 테스트

#### Deployment 패턴
```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: nginx-workload
  annotations:
    skuber-plus.io/graceful-termination: "enabled"
spec:
  replicas: 3
  selector:
    matchLabels:
      app: nginx-test
  template:
    metadata:
      labels:
        app: nginx-test
      annotations:
        skuber-plus.io/scaling-type: "zero-scaling"
    spec:
      containers:
      - name: nginx
        image: nginx:latest
        ports:
        - containerPort: 80
```

#### StatefulSet 패턴  
```yaml
apiVersion: apps/v1
kind: StatefulSet
metadata:
  name: database-workload
spec:
  serviceName: "database-service"
  replicas: 3
  template:
    metadata:
      annotations:
        skuber-plus.io/graceful-termination: "enabled"
    spec:
      containers:
      - name: mysql
        image: mysql:8.0
        env:
        - name: MYSQL_ROOT_PASSWORD
          value: "password"
```

#### DaemonSet 패턴
```yaml
apiVersion: apps/v1
kind: DaemonSet
metadata:
  name: logging-workload
spec:
  template:
    spec:
      containers:
      - name: fluentd
        image: fluent/fluentd:latest
```

### 3.2 대량 파드 생성 시나리오
```bash
#!/bin/bash
# massive-pod-creation-test.sh

# 1000개 파드 동시 생성 테스트
for i in {1..1000}; do
  kubectl run test-pod-$i --image=nginx:latest \
    --labels="scaling-type=zero-scaling" \
    --annotations="skuber-plus.io/graceful-termination=enabled" \
    --restart=Never &
done

wait  # 모든 백그라운드 작업 완료 대기

# Container Intelligence 처리 결과 확인
kubectl get events --sort-by='.lastTimestamp' | grep -i "mutation"
```

### 3.3 네트워크 지연 상황 테스트
```bash
# 네트워크 지연 시뮬레이션 (tc 사용)
sudo tc qdisc add dev eth0 root netem delay 100ms 20ms distribution normal

# Webhook 응답 시간 측정
time curl -k -X POST https://keda-webhook-server.keda-system.svc.cluster.local:443/mutate \
  -H "Content-Type: application/json" \
  -d @test-admission-review.json

# 지연 제거
sudo tc qdisc del dev eth0 root netem
```

## 🛑 4. Graceful Termination 완전성 검증

### 4.1 PreStop Hook 실행 검증
```yaml
apiVersion: v1
kind: Pod
metadata:
  name: graceful-termination-test
  annotations:
    skuber-plus.io/graceful-termination: "enabled"
spec:
  terminationGracePeriodSeconds: 60
  containers:
  - name: nginx
    image: nginx:latest
    lifecycle:
      preStop:
        exec:
          command:
          - /bin/sh
          - -c
          - |
            echo "PreStop hook executed at $(date)" >> /var/log/prestop.log
            nginx -s quit
            sleep 10
    volumeMounts:
    - name: log-volume
      mountPath: /var/log
  volumes:
  - name: log-volume
    emptyDir: {}
```

### 4.2 실제 Connection Draining 동작 테스트
```bash
#!/bin/bash
# connection-draining-test.sh

# 1. 부하 생성기 시작
ab -c 100 -t 300 http://nginx-service/ &
LOAD_PID=$!

# 2. 파드 삭제 (graceful termination 시작)  
kubectl delete pod nginx-test-pod --grace-period=60

# 3. 연결 상태 모니터링
while kubectl get pod nginx-test-pod 2>/dev/null; do
  echo "Active connections: $(netstat -an | grep :80 | grep ESTABLISHED | wc -l)"
  sleep 1
done

# 4. 부하 생성기 중단
kill $LOAD_PID
```

### 4.3 terminationGracePeriodSeconds 적용 확인
```bash
# 다양한 terminationGracePeriodSeconds 값 테스트
for grace_period in 5 15 30 60 120; do
  echo "Testing grace period: ${grace_period}s"
  
  # 파드 생성
  kubectl run grace-test-$grace_period --image=nginx:latest \
    --overrides="{\"spec\":{\"terminationGracePeriodSeconds\":$grace_period}}"
  
  # 삭제 시간 측정
  start_time=$(date +%s)
  kubectl delete pod grace-test-$grace_period --grace-period=$grace_period
  end_time=$(date +%s)
  
  actual_time=$((end_time - start_time))
  echo "Expected: ${grace_period}s, Actual: ${actual_time}s"
done
```

## 📈 5. 종합 성능 모니터링

### 5.1 메트릭 수집 대시보드
```yaml
# container-intelligence-metrics.yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: prometheus-config
data:
  prometheus.yml: |
    global:
      scrape_interval: 5s
    scrape_configs:
    - job_name: 'container-intelligence-webhook'
      kubernetes_sd_configs:
      - role: pod
        namespaces:
          names:
          - keda-system
      relabel_configs:
      - source_labels: [__meta_kubernetes_pod_label_app]
        action: keep
        regex: keda-webhook-server
      metrics_path: /metrics
      scheme: https
      tls_config:
        insecure_skip_verify: true
```

### 5.2 핵심 성능 지표 (KPI)
```prometheus
# Container Intelligence 감지 정확도
container_intelligence_detection_accuracy_rate{server_type="nginx"} > 0.95

# Webhook 응답 시간 (목표: <1ms)
histogram_quantile(0.95, webhook_request_duration_seconds{endpoint="/mutate"}) < 0.001

# 메모리 사용량 증가율 (목표: <10%)
(container_memory_usage_bytes{pod=~"keda-webhook-server.*"} - container_memory_usage_bytes{pod=~"keda-webhook-server.*"} offset 5m) / container_memory_usage_bytes{pod=~"keda-webhook-server.*"} offset 5m < 0.1

# CPU 사용률 증가율 (목표: <10%)
rate(container_cpu_usage_seconds_total{pod=~"keda-webhook-server.*"}[5m]) < 0.1
```

## 🔧 6. Error Resolution Protocol

### 6.1 자동화된 실패 감지
```bash
#!/bin/bash
# error-resolution-protocol.sh

set -e  # 모든 에러에서 즉시 중단

# 1. 감지 정확도 테스트
echo "=== 1. Running Container Intelligence Accuracy Test ==="
go test ./internal/webhook -v -run TestContainerIntelligence
if [ $? -ne 0 ]; then
    echo "❌ CRITICAL: Container Intelligence accuracy test failed"
    echo "🔍 Analyzing detection patterns..."
    go test ./internal/webhook -v -run TestSpecificServerTypes
    exit 1
fi

# 2. 성능 테스트
echo "=== 2. Running Performance Benchmark ==="
benchmark_result=$(go test ./internal/webhook -bench=BenchmarkContainerDetection -benchmem)
avg_time=$(echo "$benchmark_result" | grep "BenchmarkContainerDetection" | awk '{print $3}' | sed 's/ns\/op//')

if [ "$avg_time" -gt 1000000 ]; then  # 1ms = 1,000,000ns
    echo "❌ CRITICAL: Performance test failed - Average time: ${avg_time}ns (>1ms)"
    echo "🔧 Optimizing detection algorithm..."
    exit 1
fi

# 3. Webhook 연결 테스트
echo "=== 3. Testing Webhook Connectivity ==="
webhook_response=$(curl -k -w "%{http_code}" -o /dev/null -s \
    -X POST https://localhost:9443/mutate \
    -H "Content-Type: application/json" \
    -d @test-admission-review.json)

if [ "$webhook_response" -ne 200 ]; then
    echo "❌ CRITICAL: Webhook connectivity test failed - HTTP $webhook_response"
    echo "🔧 Checking TLS certificates..."
    openssl s_client -connect localhost:9443 -servername localhost < /dev/null
    exit 1
fi

echo "✅ All E2E tests passed successfully!"
```

### 6.2 문제 해결 단계별 가이드

#### 감지 정확도 문제
```bash
# 1. 패턴 충돌 분석
grep -r "nginx\|apache" internal/webhook/container_types.go
# 2. 최장 매치 우선 알고리즘 검증  
# 3. 새로운 패턴 규칙 추가
```

#### 성능 문제
```bash
# 1. 프로파일링 실행
go test -cpuprofile=cpu.prof -memprofile=mem.prof ./internal/webhook
# 2. 병목지점 분석
go tool pprof cpu.prof
# 3. 알고리즘 최적화
```

#### Webhook TLS 문제
```bash
# 1. 인증서 검증
openssl x509 -in certs/tls.crt -text -noout
# 2. 인증서 갱신
./webhook-certs.sh
# 3. Webhook 구성 재배포
kubectl apply -f webhook-server-deployment.yaml
```

## 🎯 7. 성공 기준 및 검증 체크리스트

### 7.1 필수 통과 기준 (PASS/FAIL)
- [ ] 10가지 서버 타입별 감지 정확도 >95%
- [ ] Webhook 평균 처리 시간 <1ms  
- [ ] 대량 파드 생성 시 Zero 실패율
- [ ] PreStop hook 실행 성공률 100%
- [ ] Graceful termination 완료율 >99%

### 7.2 성능 최적화 기준 (성능 지표)
- [ ] CPU 사용량 증가 <10%
- [ ] 메모리 사용량 증가 <10%  
- [ ] 네트워크 지연 영향 <5ms
- [ ] API 서버 부하 증가 <1%
- [ ] False Positive/Negative 비율 <5%

### 7.3 운영 안정성 기준 (모니터링 지표)
- [ ] 24시간 연속 운영 안정성 99.9%
- [ ] 시스템 리소스 고갈 Zero 발생
- [ ] 메모리 누수 Zero 발생
- [ ] TLS 인증서 자동 갱신 성공
- [ ] Prometheus 메트릭 수집 정상

## 🚀 8. 실행 계획 및 타임라인

### Phase 1: 기본 기능 검증 (1일)
- Unit Test 실행 및 정확도 측정
- Performance Benchmark 실행
- 기본 Webhook 연결 테스트

### Phase 2: 확장 테스트 (2일)
- 100개 이미지 패턴 확장 테스트
- 대량 파드 생성 시나리오 실행
- 네트워크 지연 상황 테스트

### Phase 3: 프로덕션 시뮬레이션 (2일)
- 실제 워크로드 패턴 적용
- 24시간 연속 운영 테스트
- 장애 복구 시나리오 테스트

### Phase 4: 최종 검증 (1일)
- 전체 성능 지표 종합 분석
- 문서화 및 리포트 작성
- 운영 가이드 업데이트

**총 예상 소요시간**: 6일
**성공률 목표**: E2E 테스트 100% 달성
**품질 보증**: Zero Critical Issue 정책

---

**최종 목표**: Container Intelligence가 프로덕션 환경에서 안정적으로 동작하며, 10가지 서버 타입을 정확하게 감지하고, 완벽한 Graceful Termination을 수행하는 것을 100% 보장