# KEDA Container-Aware Processing 확장 테스트 계획 (9→21개)

## 🎯 목표: 철저한 검증으로 100% 안정성 보장

### 현재 테스트 현황
- ✅ **기존 9개 테스트**: 100% 성공률 (9/9)
- 🎯 **목표 확장**: 21개 테스트 (12개 신규 추가)
- 📊 **서버 타입 커버리지**: 8개 (nginx, apache, httpd, tomcat, jetty, Node.js, JVM, Python)

## 📋 신규 12개 테스트 시나리오

### **Container Detection 테스트 (4개)**

**Test 10: Node.js Container Detection**
- 목적: Node.js 이미지 패턴 감지 정확성 검증
- 검증 항목: node:18, nodejs:latest, npm:8, custom node apps
- 예상 결과: isWebServerContainer() = true

**Test 11: JVM Container Detection** 
- 목적: JVM 이미지 패턴 감지 정확성 검증
- 검증 항목: openjdk:11, spring-boot, maven:3, gradle:7
- 예상 결과: isWebServerContainer() = true

**Test 12: Python Container Detection**
- 목적: Python 이미지 패턴 감지 정확성 검증  
- 검증 항목: python:3.9, django, flask, fastapi, gunicorn
- 예상 결과: isWebServerContainer() = true

**Test 13: Multi-Container Pod Detection**
- 목적: 여러 서버 타입이 섞인 Pod 처리 검증
- 검증 항목: nginx + node + python 컨테이너 조합
- 예상 결과: 모든 웹서버 컨테이너에 preStop hook 주입

### **PreStop Hook 생성 테스트 (4개)**

**Test 14: Node.js PreStop Hook Validation**
- 목적: Node.js 맞춤 graceful shutdown 검증
- 검증 항목: SIGTERM, pm2 지원, 프로세스 kill 명령어
- 예상 결과: PreStop hook에 node 관련 명령어 포함

**Test 15: JVM PreStop Hook Validation**
- 목적: JVM 맞춤 graceful shutdown 검증
- 검증 항목: Spring Boot actuator, java process termination
- 예상 결과: PreStop hook에 actuator endpoint + java kill 포함

**Test 16: Python PreStop Hook Validation**
- 목적: Python 맞춤 graceful shutdown 검증
- 검증 항목: gunicorn, uwsgi, python process termination
- 예상 결과: PreStop hook에 python 관련 명령어 포함

**Test 17: Universal PreStop Hook Validation**
- 목적: 모든 서버 타입을 포함한 통합 script 검증
- 검증 항목: nginx, apache, node, java, python 모든 명령어 포함
- 예상 결과: 30초 delay + 모든 서버 타입 graceful shutdown

### **시스템 통합 테스트 (2개)**

**Test 18: Namespace Exclusion Validation**
- 목적: 시스템 namespace 제외 로직 검증
- 검증 항목: kube-system, kube-public, kube-node-lease 제외
- 예상 결과: 시스템 namespace Pod는 webhook 대상에서 제외

**Test 19: Real Pod Mutation Test**
- 목적: 실제 Pod에 대한 Mutation 동작 검증
- 검증 항목: 실제 K8s에 Pod 배포 후 terminationGracePeriodSeconds, preStop hook 확인
- 예상 결과: Pod spec에 graceful termination 설정 정확히 주입

### **성능 및 안정성 테스트 (2개)**

**Test 20: Performance Benchmark**
- 목적: 확장된 서버 타입 감지 성능 검증
- 검증 항목: 1000개 이미지에 대한 감지 시간 < 100ms
- 예상 결과: 성능 저하 없이 모든 서버 타입 감지

**Test 21: Error Handling & Fallback**
- 목적: 오류 상황에서의 안정적 동작 검증
- 검증 항목: 잘못된 이미지명, 네트워크 오류 시 fallback
- 예상 결과: 오류 발생 시에도 기본 graceful termination 적용

## 🎯 성공 기준

### 기술적 검증
- [ ] 21/21 테스트 100% 성공
- [ ] 8개 서버 타입 완벽 감지
- [ ] PreStop hook 정확한 생성
- [ ] 성능 기준 달성 (감지 < 100ms)
- [ ] 오류 처리 완벽 동작

### 품질 보증
- [ ] 기존 9/9 테스트 성공률 유지
- [ ] TDD 방식 모든 신규 테스트 적용
- [ ] Error Protocol 준수 (2회 실패 시 웹 검색)
- [ ] Hard Think 원칙 모든 단계 적용

## 🚨 예상 위험 요소

1. **테스트 복잡성 증가**: Mock 데이터, 환경 설정 복잡화
2. **실행 시간 증가**: 21개 테스트 → CI/CD 파이프라인 영향
3. **의존성 문제**: 새로운 테스트 간 상호 의존성
4. **리소스 사용량**: K8s 클러스터 리소스 요구사항 증가
5. **유지보수 부담**: 테스트 케이스 관리 복잡성

## 📊 구현 전략

### Phase 1: Container Detection 테스트 (Test 10-13)
- 우선순위: 높음
- 예상 소요시간: 2-3 시간
- 리스크: 낮음

### Phase 2: PreStop Hook 테스트 (Test 14-17)  
- 우선순위: 높음
- 예상 소요시간: 3-4 시간
- 리스크: 중간

### Phase 3: 시스템 통합 테스트 (Test 18-19)
- 우선순위: 중간
- 예상 소요시간: 2-3 시간
- 리스크: 높음 (실제 K8s 환경 필요)

### Phase 4: 성능 및 안정성 테스트 (Test 20-21)
- 우선순위: 중간
- 예상 소요시간: 2-3 시간  
- 리스크: 중간

## 💡 Hard Think 결론

**냉철한 판단**: 점진적 구현으로 위험 최소화
**전략**: Phase별 완전 검증 후 다음 단계 진행
**원칙**: 절대 문제나 버그 넘기지 않기