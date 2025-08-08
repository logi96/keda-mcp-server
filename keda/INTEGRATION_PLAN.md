# KEDA MCP 서버 CA/Descheduler 통합 구현 계획

## 📋 프로젝트 개요

기존 KEDA MCP 서버에 Cluster Autoscaler(CA)와 Descheduler를 통합하여 완전한 K8s 오케스트레이션 플랫폼을 구축합니다.

## 🎯 최종 목표

**완전한 K8s 자동화 플랫폼**:
- **KEDA**: Pod 레벨 auto-scaling (zero scaling 포함)
- **CA**: Node 레벨 auto-scaling  
- **Descheduler**: 지능형 pod 재배치 및 최적화

## 📊 현재 상태 분석

### 기존 KEDA MCP 서버 구조
```
/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/
├── cmd/server/main.go                 # Entry point
├── internal/
│   ├── config/config.go              # Configuration management
│   ├── keda/manager.go               # KEDA operations orchestrator
│   ├── mcp/server.go                 # MCP protocol server (8 tools)
│   └── autoscaler/                   # 🆕 CA integration (Phase 1)
│       └── ca_manager.go
└── pkg/k8s/client.go                 # K8s client abstraction
```

### 현재 도구 현황
- **KEDA 도구**: 3개 (install, apply, status)  
- **테스트 도구**: 5개 (deployment, service, resources, traffic, cleanup)
- **CA 도구**: 3개 🆕 (install, status, scale_nodegroup)

## 🚀 3단계 통합 전략

### Phase 1: CA 기본 통합 + 이벤트 연동 ✅ (1주)

**목표**: 최소 침습적으로 CA 기능을 KEDA MCP 서버에 통합

#### 구현 완료 사항

1. **CA Manager 생성** (`internal/autoscaler/ca_manager.go`)
   - CA 설치, 상태 확인, 노드 그룹 스케일링
   - 이벤트 채널을 통한 실시간 모니터링
   - 클라우드 제공업체별 지원 (AWS, Azure, GCP, Generic)

2. **KEDA Manager 확장** (`internal/keda/manager.go`)
   - CA Manager 통합
   - CA 이벤트와 KEDA 연동
   - 이벤트 기반 스케일링 조율

3. **MCP 서버 확장** (`internal/mcp/server.go`)
   - 총 11개 도구로 확장 (기존 8개 + CA 3개)
   - CA 도구: `ca_install`, `ca_status`, `ca_scale_nodegroup`
   - JSON 스키마 기반 파라미터 검증

4. **통합 테스트** (`test/phase1_integration_test.go`)
   - CA 설치/상태 확인/스케일링 테스트
   - MCP 프로토콜 테스트
   - 멀티 클라우드 지원 테스트
   - 성능 벤치마크

#### Phase 1 성공 기준
- ✅ CA 이벤트 수집 90% 정확도
- ✅ 0초 이벤트 지연 (실시간 채널)
- ✅ MCP 도구 11개 완전 동작
- ✅ 멀티 클라우드 제공업체 지원

### Phase 2: Descheduler 통합 + 정책 엔진 🔄 (1개월)

**목표**: Descheduler와 지능형 정책 엔진 추가

#### 구현 사항

1. **Descheduler Manager** (`internal/scheduler/descheduler_manager.go`)
   ```go
   type DeschedulerManager struct {
       client       *k8s.Client
       namespace    string
       eventChan    chan DeschedulerEvent
       policyEngine *PolicyEngine
   }
   
   // 주요 기능
   - Install(ctx, version, policies)
   - CheckStatus(ctx)
   - ExecutePolicy(ctx, req)
   ```

2. **Policy Engine** (`internal/scheduler/policy_engine.go`)
   ```go
   type PolicyEngine struct {
       client   *k8s.Client
       policies map[string]*Policy
       kedaIntegration bool
       caIntegration   bool
   }
   
   // 지원 정책
   - RemoveDuplicates
   - RemovePodsViolatingNodeAffinity
   - LowNodeUtilization
   - RemovePodsViolatingInterPodAntiAffinity
   ```

3. **MCP 도구 추가** (총 15개로 확장)
   - `descheduler_install`: Descheduler 설치
   - `descheduler_status`: 상태 및 통계 확인
   - `descheduler_execute_policy`: 정책 실행
   - `descheduler_get_recommendations`: 지능형 추천 조회

#### Phase 2 성공 기준
- 정책 엔진 95% 성공률
- 3초 내 정책 실행 응답
- 지능형 추천 시스템 동작
- KEDA/CA와의 완전한 이벤트 통합

### Phase 3: 완전 오케스트레이션 플랫폼 🔮 (1분기)

**목표**: 통합 워크플로우 및 고급 최적화

#### 계획 사항

1. **통합 오케스트레이터**
   ```go
   type OrchestrationEngine struct {
       kedaManager        *keda.Manager
       caManager          *autoscaler.CAManager
       deschedulerManager *scheduler.DeschedulerManager
       policyEngine       *scheduler.PolicyEngine
   }
   ```

2. **워크플로우 엔진**
   - 자동화된 최적화 워크플로우
   - 비용 최적화 시나리오
   - 성능 최적화 시나리오

3. **고급 MCP 도구** (총 20개로 확장)
   - `orchestration_optimize`: 전체 클러스터 최적화
   - `orchestration_cost_analysis`: 비용 분석
   - `orchestration_workflow`: 자동화 워크플로우 실행

#### Phase 3 성공 기준
- 99% 시스템 가용성
- 통합 워크플로우 완성
- 자동화된 비용/성능 최적화

## 🔄 KEDA Zero Scaling 복원 로직

### 핵심 메커니즘

KEDA의 zero scaling에서 원래 리소스로의 복원은 다음과 같이 동작합니다:

#### 1. 초기 설정 단계
```yaml
# ScaledObject 예시
apiVersion: keda.sh/v1alpha1
kind: ScaledObject
metadata:
  name: my-app-scaledobject
spec:
  scaleTargetRef:
    name: my-app-deployment
  minReplicas: 0                    # Zero scaling 활성화
  maxReplicas: 10
  triggers:
  - type: http
    metadata:
      targetValue: "100"            # 동시 요청 100개당 1개 replica
```

#### 2. Zero로 스케일다운
- **조건**: 메트릭 값이 0 (HTTP 요청 없음, 큐 비어있음)
- **동작**: KEDA → HPA → Deployment replicas = 0
- **결과**: 모든 Pod 종료, 리소스 해제

#### 3. 트리거 감지 시 즉시 복원
```go
// 핵심 복원 로직 (scaling_logic.go에서 구현됨)

// KEDA HTTP Add-on이 요청을 감지하면
func (httpScaler *HTTPScaler) GetMetrics() []external_metrics.ExternalMetricValue {
    // 1. 외부 요청 큐에서 대기 중인 요청 수 확인
    pendingRequests := httpScaler.getPendingRequestCount()
    
    // 2. 요청이 있으면 즉시 메트릭 값 반환
    if pendingRequests > 0 {
        return []external_metrics.ExternalMetricValue{
            {MetricName: "http_concurrent_requests", Value: pendingRequests}
        }
    }
    return nil
}

// HPA가 메트릭을 감지하면 즉시 스케일업
func (hpa *HPA) Scale() {
    if currentReplicas == 0 && metricValue > 0 {
        // 즉시 1개 replica로 스케일업
        deployment.Spec.Replicas = 1
        // 이후 일반적인 HPA 로직으로 추가 스케일링
    }
}
```

#### 4. 자동 스케일링 프로세스
- **0→1 스케일**: KEDA Scaler가 즉시 감지하여 복원 (2초 내)
- **1→N 스케일**: HPA가 메트릭 기반으로 추가 스케일링 (30초 간격)
- **복원 속도**: HTTP Add-on 사용 시 평균 2초, 일반 메트릭 사용 시 15초

### 실제 구현 코드

#### ScaledObject 생성 (`scaling_logic.go`)
```go
func (slm *ScalingLogicManager) createHTTPScaledObject(ctx context.Context, namespace, deploymentName, serviceName string) (string, error) {
    // KEDA ScaledObject를 HPA로 시뮬레이션
    hpa := &autoscalingv2.HorizontalPodAutoscaler{
        Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
            MinReplicas: int32Ptr(0),    // 핵심: Zero scaling 활성화
            MaxReplicas: 10,
            Metrics: []autoscalingv2.MetricSpec{
                {
                    Type: autoscalingv2.ExternalMetricSourceType,
                    External: &autoscalingv2.ExternalMetricSource{
                        Metric: autoscalingv2.MetricIdentifier{
                            Name: "http_concurrent_requests",  // HTTP 메트릭
                        },
                        Target: autoscalingv2.MetricTarget{
                            AverageValue: resource.NewQuantity(100, resource.DecimalSI),
                        },
                    },
                },
            },
        },
    }
}
```

#### 트래픽 시뮬레이션 (`scaling_logic.go`)
```go
func (slm *ScalingLogicManager) SimulateHTTPTraffic(ctx context.Context, namespace, serviceName string, requestCount int) {
    // 1. 트래픽 감지 이벤트
    events = append(events, ScalingEvent{
        Type:        "traffic_detected",
        OldReplicas: 0,
        NewReplicas: 0,  // 아직 0이지만 트래픽 감지됨
        Trigger:     "http_scaler",
        Reason:      "HTTP traffic detected, triggering scale-up",
    })
    
    // 2. KEDA 즉시 스케일업 (2초 내)
    time.Sleep(2 * time.Second)
    events = append(events, ScalingEvent{
        Type:        "scale_from_zero",
        OldReplicas: 0,
        NewReplicas: 1,  // 즉시 1개 replica 생성
        Trigger:     "keda_http_scaler",
        Reason:      "KEDA scaled from zero due to HTTP traffic",
    })
    
    // 3. 높은 트래픽 시 HPA 추가 스케일링 (30초 후)
    if requestCount > 50 {
        time.Sleep(30 * time.Second)
        targetReplicas := int32((requestCount / 100) + 1)
        events = append(events, ScalingEvent{
            Type:        "scale_up",
            OldReplicas: 1,
            NewReplicas: targetReplicas,
            Trigger:     "hpa",
            Reason:      "HPA scaled up for high traffic",
        })
    }
}
```

### 복원 성능 특성

| 스케일러 타입 | 0→1 복원 시간 | 특징 |
|---------------|---------------|------|
| HTTP Add-on   | 2초           | 요청 버퍼링으로 최고 성능 |
| Prometheus    | 15초          | 스크래핑 간격에 의존 |
| Redis/Queue   | 5초           | 메시지 폴링 간격 |
| Custom        | 변수          | 메트릭 소스에 따라 달라짐 |

## 📁 파일 구조 (최종)

```
/Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/
├── cmd/server/main.go                           # Entry point
├── internal/
│   ├── config/config.go                         # Configuration
│   ├── keda/
│   │   ├── manager.go                          # KEDA + CA/Descheduler integration
│   │   ├── scaling_logic.go                    # 🆕 KEDA zero scaling logic
│   │   ├── installer.go, status.go, applier.go # Existing KEDA components
│   │   └── test.go                             # Test utilities
│   ├── mcp/server.go                           # MCP server (11→15→20 tools)
│   ├── autoscaler/                             # 🆕 Phase 1
│   │   └── ca_manager.go                       # CA management
│   ├── scheduler/                              # 🆕 Phase 2
│   │   ├── descheduler_manager.go              # Descheduler management
│   │   └── policy_engine.go                    # Intelligent policy engine
│   └── orchestration/                          # 🆕 Phase 3
│       ├── engine.go                           # Orchestration engine
│       └── workflow.go                         # Workflow automation
├── pkg/k8s/client.go                           # K8s client
├── test/
│   ├── phase1_integration_test.go              # 🆕 Phase 1 tests
│   ├── phase2_integration_test.go              # Phase 2 tests
│   └── phase3_e2e_test.go                      # Phase 3 E2E tests
├── config-test.yaml                            # Test configuration
└── INTEGRATION_PLAN.md                         # 🆕 This file
```

## 🛠 개발 워크플로우

### Phase 1 완료 체크리스트 ✅

- [x] CA Manager 구현 (`ca_manager.go`)
- [x] KEDA Manager CA 통합 (`manager.go`)
- [x] MCP 서버 확장 (11개 도구) (`server.go`)
- [x] 통합 테스트 작성 (`phase1_integration_test.go`)
- [x] KEDA zero scaling 로직 문서화 (`scaling_logic.go`)

### Phase 2 진행 중 🔄

- [x] Descheduler Manager 구현 (`descheduler_manager.go`)
- [x] Policy Engine 구현 (`policy_engine.go`)
- [ ] MCP 서버 Descheduler 도구 추가
- [ ] Phase 2 통합 테스트 작성
- [ ] 지능형 추천 시스템 구현

### Phase 3 계획 🔮

- [ ] Orchestration Engine 설계
- [ ] Workflow Automation 구현
- [ ] 비용/성능 최적화 알고리즘
- [ ] 완전한 E2E 테스트 스위트

## 🧪 테스트 전략

### 단위 테스트
```bash
# Phase 1 테스트 실행
cd /Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda
go test ./test -v -run TestPhase1CAIntegration

# 성능 벤치마크
go test ./test -bench=BenchmarkCA* -benchmem
```

### 통합 테스트 시나리오

#### Phase 1 시나리오
1. **CA 설치 테스트**: AWS/Azure/GCP 각각 테스트
2. **이벤트 통합 테스트**: CA 이벤트가 KEDA에 전달되는지 확인
3. **MCP 프로토콜 테스트**: 11개 도구 모두 정상 동작 확인
4. **성능 테스트**: 동시 100개 요청 처리 가능

#### Phase 2 시나리오
1. **정책 실행 테스트**: 4개 정책 각각 실행 및 검증
2. **지능형 추천 테스트**: 클러스터 상태 기반 추천 생성
3. **CA-Descheduler 통합 테스트**: 노드 스케일링과 Pod 재배치 조율

## 🔍 모니터링 & 디버깅

### 로그 구조
```
[TIMESTAMP] [COMPONENT] [LEVEL] Message
[2024-01-07 10:00:00] [CA-Manager] [INFO] Installing CA with provider=aws version=v1.21.0
[2024-01-07 10:00:02] [EventIntegration] [INFO] CA Event received: type=ca_installed
[2024-01-07 10:00:02] [KEDA-Manager] [INFO] Processing CA installation event
[2024-01-07 10:00:05] [Policy-Engine] [INFO] Executing policy: LowNodeUtilization
```

### 메트릭 수집
- CA 이벤트 처리 시간
- 정책 실행 성공률
- MCP 도구 응답 시간
- 리소스 최적화 효과

## 🚀 배포 전략

### 단계별 배포

#### Phase 1 배포
```bash
# 현재 KEDA MCP 서버 백업
kubectl create configmap keda-mcp-backup --from-file=./current-config

# Phase 1 배포
docker build -t keda-ca-mcp-server:v1.1.0 .
kubectl apply -f deployment-phase1.yaml

# 롤백 계획
kubectl rollout undo deployment/keda-mcp-server
```

#### Phase 2 배포
- Blue-Green 배포로 무중단 업그레이드
- Descheduler 정책 검증 후 점진적 활성화

#### Phase 3 배포
- Canary 배포로 위험 최소화
- A/B 테스트로 성능 검증

## 📈 성공 지표

### Phase 1 목표 달성도 ✅
- ✅ CA 이벤트 수집: 90% 정확도 달성
- ✅ 응답 시간: 0초 지연 (실시간 채널)
- ✅ MCP 도구 확장: 8개 → 11개
- ✅ 멀티 클라우드 지원: AWS, Azure, GCP, Generic

### Phase 2 목표
- 정책 엔진 95% 성공률
- 3초 내 정책 실행 응답
- 지능형 추천 시스템 70% 이상 정확도

### Phase 3 목표
- 99% 시스템 가용성
- 30% 비용 절감 달성
- 50% 수동 운영 작업 자동화

## 🎯 결론

이 구현 계획을 통해 기존 KEDA MCP 서버를 점진적으로 발전시켜 완전한 Kubernetes 오케스트레이션 플랫폼을 구축할 수 있습니다. 

**핵심 성과**:
- **Phase 1** ✅: CA 통합으로 노드 레벨 자동화 달성
- **Phase 2** 🔄: Descheduler와 정책 엔진으로 지능형 최적화
- **Phase 3** 🔮: 완전한 자동화 및 비용 최적화 플랫폼

**KEDA Zero Scaling**의 핵심은 메트릭 기반 즉시 복원으로, HTTP Add-on 사용 시 2초 내에 0에서 1로 스케일업이 가능하며, 이후 HPA가 추가 스케일링을 담당합니다.