# 🚨 KEDA MCP HTTP 복원 로직 Critical Fix

## 문제 요약
현재 KEDA MCP 서버는 zero scaling 후 HTTP 복원이 작동하지 않습니다.
HTTPScaledObject 생성은 되지만, 트래픽 라우팅이 HTTP Interceptor로 가지 않아 404 에러 발생.

## 즉시 수정해야 할 파일들

### 1. apply.go - updateServiceForZeroResource 함수 완전 교체

```go
// 현재 코드 (line 131-149) - 불완전
func (a *Applier) updateServiceForZeroResource(ctx context.Context, service *corev1.Service, deployment *appsv1.Deployment) error {
    service.Annotations["keda.sh/http-interceptor-enabled"] = "true"
    // ... 기본적 annotation만 설정
}

// 🔥 필수 수정: 완전한 HTTP Interceptor 라우팅
func (a *Applier) updateServiceForZeroResource(ctx context.Context, service *corev1.Service, deployment *appsv1.Deployment) error {
    // 1. 모든 필수 annotation 추가
    if service.Annotations == nil {
        service.Annotations = make(map[string]string)
    }
    
    service.Annotations["keda.sh/http-interceptor-enabled"] = "true"
    service.Annotations["keda.sh/http-scaledobject"] = deployment.Name
    service.Annotations["keda.sh/http-interceptor-proxy-host"] = "keda-add-ons-http-interceptor-proxy.keda.svc.cluster.local"
    service.Annotations["keda.sh/http-interceptor-timeout"] = "30s"
    
    // 2. 🚨 가장 중요: Service 엔드포인트를 HTTP Interceptor로 변경
    // 원본 service selector 백업
    if service.Annotations["keda.sh/original-selector"] == "" {
        originalSelector, _ := json.Marshal(service.Spec.Selector)
        service.Annotations["keda.sh/original-selector"] = string(originalSelector)
    }
    
    // Service를 HTTP Interceptor로 라우팅
    service.Spec.Selector = map[string]string{
        "app.kubernetes.io/name": "keda-add-ons-http-interceptor",
        "app.kubernetes.io/instance": "keda-add-ons-http",
    }
    
    // Service 업데이트
    _, err := a.client.Clientset.CoreV1().Services(service.Namespace).Update(ctx, service, metav1.UpdateOptions{})
    return err
}
```

### 2. apply.go - createHTTPScaledObject 함수 수정

```go
// line 152-223 수정 필요
func (a *Applier) createHTTPScaledObject(ctx context.Context, deployment *appsv1.Deployment, service *corev1.Service, servicePort int32) error {
    httpScaledObject := &unstructured.Unstructured{
        Object: map[string]interface{}{
            "apiVersion": "http.keda.sh/v1alpha1",
            "kind":       "HTTPScaledObject",
            "metadata": map[string]interface{}{
                "name":      deployment.Name + "-httpscaledobject",
                "namespace": deployment.Namespace,
            },
            "spec": map[string]interface{}{
                "scaleTargetRef": map[string]interface{}{
                    "name":       deployment.Name,
                    "kind":       "Deployment",
                    "apiVersion": "apps/v1",
                    "service":    service.Name,
                    "port":       servicePort,
                },
                "replicas": map[string]interface{}{
                    "min": 0,
                    "max": maxReplicas,
                },
                "targetPendingRequests": 100,
                "scaledownPeriod":       180,
                // 🔥 추가: HTTP Add-on 연동 설정
                "interceptor": map[string]interface{}{
                    "proxyService": map[string]interface{}{
                        "name":      "keda-add-ons-http-interceptor-proxy",
                        "namespace": "keda",
                        "port":      8080,
                    },
                },
            },
        },
    }
    
    // HTTPScaledObject 생성
    gvr := schema.GroupVersionResource{
        Group:    "http.keda.sh",
        Version:  "v1alpha1", 
        Resource: "httpscaledobjects",
    }
    
    _, err := a.client.DynamicClient.Resource(gvr).Namespace(deployment.Namespace).
        Create(ctx, httpScaledObject, metav1.CreateOptions{})
    
    return err
}
```

### 3. 새 파일 추가: service_restoration.go

```go
// 새 파일: /Users/tw.kim/Documents/AGA/test/skuber-plus-back/mcp-server/keda/internal/keda/service_restoration.go

package keda

import (
    "context"
    "encoding/json"
    "fmt"
    
    corev1 "k8s.io/api/core/v1"
    metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// restoreServiceFromZeroResource - Zero Resource Off 시 Service 원복
func (a *Applier) restoreServiceFromZeroResource(ctx context.Context, service *corev1.Service) error {
    // 백업된 original selector 복원
    originalSelectorStr, exists := service.Annotations["keda.sh/original-selector"]
    if !exists {
        return fmt.Errorf("original selector not found in annotations")
    }
    
    var originalSelector map[string]string
    if err := json.Unmarshal([]byte(originalSelectorStr), &originalSelector); err != nil {
        return fmt.Errorf("failed to unmarshal original selector: %w", err)
    }
    
    // Service selector를 원본으로 복원
    service.Spec.Selector = originalSelector
    
    // KEDA HTTP 관련 annotation 제거
    delete(service.Annotations, "keda.sh/http-interceptor-enabled")
    delete(service.Annotations, "keda.sh/http-scaledobject") 
    delete(service.Annotations, "keda.sh/http-interceptor-proxy-host")
    delete(service.Annotations, "keda.sh/http-interceptor-timeout")
    delete(service.Annotations, "keda.sh/original-selector")
    
    // Service 업데이트
    _, err := a.client.Clientset.CoreV1().Services(service.Namespace).Update(ctx, service, metav1.UpdateOptions{})
    return err
}
```

### 4. manager.go - Zero Resource Off 메서드 추가

```go
// manager.go에 추가
func (m *Manager) RemoveZeroScaling(ctx context.Context, namespace, deployment string) (*RemoveResult, error) {
    // 1. HTTPScaledObject 삭제
    gvr := schema.GroupVersionResource{
        Group:    "http.keda.sh", 
        Version:  "v1alpha1",
        Resource: "httpscaledobjects",
    }
    
    err := m.client.DynamicClient.Resource(gvr).Namespace(namespace).
        Delete(ctx, deployment+"-httpscaledobject", metav1.DeleteOptions{})
    if err != nil {
        return nil, fmt.Errorf("failed to delete HTTPScaledObject: %w", err)
    }
    
    // 2. Service 원복
    service, err := m.client.Clientset.CoreV1().Services(namespace).Get(ctx, deployment+"-service", metav1.GetOptions{})
    if err != nil {
        return nil, fmt.Errorf("failed to get service: %w", err)
    }
    
    if err := m.applier.restoreServiceFromZeroResource(ctx, service); err != nil {
        return nil, fmt.Errorf("failed to restore service: %w", err)  
    }
    
    return &RemoveResult{
        Success: true,
        Message: "Zero scaling removed successfully",
        HTTPScaledObjectDeleted: true,
        ServiceRestored: true,
    }, nil
}

type RemoveResult struct {
    Success                 bool   `json:"success"`
    Message                 string `json:"message"`
    HTTPScaledObjectDeleted bool   `json:"httpScaledObjectDeleted"`
    ServiceRestored         bool   `json:"serviceRestored"`
}
```

### 5. server.go - MCP 도구 추가

```go
// server.go registerTools()에 추가
s.tools["keda_remove"] = Tool{
    Name:        "keda_remove",
    Description: "Remove zero scaling and restore original service",
    Parameters: json.RawMessage(`{
        "type": "object",
        "properties": {
            "namespace": {"type": "string", "description": "Kubernetes namespace"},
            "deployment": {"type": "string", "description": "Deployment name"}
        },
        "required": ["namespace", "deployment"]
    }`),
    Handler: s.handleRemoveZeroScaling,
}

func (s *MCPServer) handleRemoveZeroScaling(ctx context.Context, params json.RawMessage) (interface{}, error) {
    var req ApplyRequest
    if err := json.Unmarshal(params, &req); err != nil {
        return nil, fmt.Errorf("failed to parse remove parameters: %w", err)
    }

    log.Printf("Removing zero scaling from %s/%s", req.Namespace, req.Deployment)

    result, err := s.kedaManager.RemoveZeroScaling(ctx, req.Namespace, req.Deployment)
    if err != nil {
        return nil, fmt.Errorf("zero scaling removal failed: %w", err)
    }

    return result, nil
}
```

## 테스트 검증 방법

### 1. HTTP 복원 플로우 테스트
```bash
# 1. Zero scaling 적용
echo '{"method":"tools/call","params":{"name":"keda_apply","arguments":{"namespace":"test","deployment":"nginx-test"}}}' | ./keda-mcp-server

# 2. HTTP 요청 테스트 (복원 확인)
curl -v http://nginx-test.test.svc.cluster.local/
# 예상: 2-5초 후 정상 응답 (404가 아님)

# 3. Pod 복원 확인
kubectl get pods -n test --watch
# 예상: curl 요청 후 2-5초 내에 nginx-test pod 생성됨
```

### 2. 성능 벤치마크
```bash
# 복원 시간 측정
time curl http://nginx-test.test.svc.cluster.local/
# 목표: 5초 이내 응답
```

## 수정 우선순위
1. **즉시**: apply.go의 updateServiceForZeroResource 함수 수정
2. **1일 내**: service_restoration.go 추가 및 Remove 기능 구현  
3. **3일 내**: 전체 통합 테스트 및 성능 검증

이 수정사항들을 적용하면 KEDA MCP 서버가 실제로 작동하는 zero scaling with HTTP restoration을 제공할 수 있습니다.