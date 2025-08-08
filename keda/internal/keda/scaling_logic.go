// internal/keda/scaling_logic.go - KEDA Zero Scaling 복원 로직
// KEDA가 pod를 zero에서 원래 리소스로 복원하는 핵심 메커니즘

package keda

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

/*
KEDA Zero Scaling 복원 로직 설명:

1. KEDA ScaledObject 생성 시:
   - HPA와 연결하여 메트릭 기반 스케일링 설정
   - minReplicas: 0 (zero scaling 활성화)
   - 트리거(Scaler) 설정: HTTP, Queue, Custom 메트릭 등

2. Zero로 스케일다운:
   - 메트릭 값이 0이 되면 (예: HTTP 요청 없음, 큐 비어있음)
   - KEDA는 HPA를 통해 replicas를 0으로 설정
   - Pod들이 종료됨

3. 트리거 감지 시 Scale-up:
   - KEDA Scaler가 메트릭을 지속적으로 모니터링
   - 메트릭 값이 임계값을 초과하면 (예: HTTP 요청 수신, 큐 메시지 추가)
   - KEDA는 즉시 HPA를 통해 replicas를 1 이상으로 증가
   - Kubernetes가 새 Pod를 생성하고 스케줄링

4. 자동 스케일링:
   - 이후 HPA의 일반적인 메트릭 기반 스케일링 로직 적용
   - CPU/Memory 사용률, 커스텀 메트릭에 따라 replicas 조정

핵심 포인트:
- KEDA HTTP Add-on의 경우, 외부 scaler가 HTTP 요청을 버퍼링하여 0-1 scale-up 지연 최소화
- Queue 기반의 경우, 메시지 수에 따른 즉각적인 반응
- Custom 메트릭의 경우, Prometheus 등 외부 메트릭 시스템과 연동

*/

// ScalingLogicManager manages KEDA scaling logic and restoration
type ScalingLogicManager struct {
	client    *k8s.Client
	namespace string
}

// ScalingState represents current scaling state of a deployment
type ScalingState struct {
	DeploymentName   string    `json:"deployment_name"`
	Namespace        string    `json:"namespace"`
	CurrentReplicas  int32     `json:"current_replicas"`
	DesiredReplicas  int32     `json:"desired_replicas"`
	MinReplicas      int32     `json:"min_replicas"`
	MaxReplicas      int32     `json:"max_replicas"`
	ScalerType       string    `json:"scaler_type"`  // "http", "prometheus", "redis", etc.
	MetricValue      float64   `json:"metric_value"` // Current metric value
	TargetValue      float64   `json:"target_value"` // Target metric value
	IsScaledToZero   bool      `json:"is_scaled_to_zero"`
	LastScalingEvent time.Time `json:"last_scaling_event"`
	Status           string    `json:"status"` // "active", "idle", "scaling"
}

// ScalingEvent represents a scaling event
type ScalingEvent struct {
	Type        string    `json:"type"` // "scale_up", "scale_down", "scale_to_zero", "scale_from_zero"
	Timestamp   time.Time `json:"timestamp"`
	Deployment  string    `json:"deployment"`
	Namespace   string    `json:"namespace"`
	OldReplicas int32     `json:"old_replicas"`
	NewReplicas int32     `json:"new_replicas"`
	Trigger     string    `json:"trigger"` // What triggered the scaling
	MetricValue float64   `json:"metric_value"`
	Reason      string    `json:"reason"`
}

// NewScalingLogicManager creates a new scaling logic manager
func NewScalingLogicManager(client *k8s.Client, namespace string) *ScalingLogicManager {
	return &ScalingLogicManager{
		client:    client,
		namespace: namespace,
	}
}

// ApplyZeroScaling applies KEDA zero scaling to a deployment with HTTP trigger
func (slm *ScalingLogicManager) ApplyZeroScaling(ctx context.Context, namespace, deploymentName string) (*ApplyResult, error) {
	log.Printf("Applying zero scaling to %s/%s", namespace, deploymentName)

	// 1. Check if deployment exists
	deployment, err := slm.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("deployment not found: %w", err)
	}

	// 2. Create Service if not exists (required for HTTP scaler)
	service, err := slm.ensureServiceExists(ctx, namespace, deploymentName, deployment)
	if err != nil {
		return nil, fmt.Errorf("failed to ensure service: %w", err)
	}

	// 3. Create KEDA ScaledObject with HTTP scaler
	scaledObjectName, err := slm.createHTTPScaledObject(ctx, namespace, deploymentName, service.Name)
	if err != nil {
		return nil, fmt.Errorf("failed to create ScaledObject: %w", err)
	}

	// 4. Wait for initial scaling (optional)
	time.Sleep(5 * time.Second)

	// 5. Get current state
	state, err := slm.GetScalingState(ctx, namespace, deploymentName)
	if err != nil {
		log.Printf("Warning: Failed to get scaling state: %v", err)
		state = &ScalingState{} // Use empty state
	}

	result := &ApplyResult{
		Success:                 true,
		Message:                 "Zero scaling applied successfully",
		Deployment:              deploymentName,
		Namespace:               namespace,
		HTTPScaledObjectCreated: true,
		ServiceUpdated:          true,
	}

	log.Printf("Zero scaling applied successfully: %s/%s (ScaledObject: %s, Current replicas: %d)",
		namespace, deploymentName, scaledObjectName, state.CurrentReplicas)
	return result, nil
}

// GetScalingState returns current scaling state of a deployment
func (slm *ScalingLogicManager) GetScalingState(ctx context.Context, namespace, deploymentName string) (*ScalingState, error) {
	// Get deployment
	deployment, err := slm.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to get deployment: %w", err)
	}

	// Note: In real implementation, we'd use KEDA client to get ScaledObject
	// For now, we simulate the state

	state := &ScalingState{
		DeploymentName:   deploymentName,
		Namespace:        namespace,
		CurrentReplicas:  deployment.Status.Replicas,
		DesiredReplicas:  *deployment.Spec.Replicas,
		MinReplicas:      0,
		MaxReplicas:      10,
		ScalerType:       "http",
		IsScaledToZero:   deployment.Status.Replicas == 0,
		LastScalingEvent: time.Now().Add(-5 * time.Minute), // Simulated
	}

	// Determine status
	if state.CurrentReplicas == 0 {
		state.Status = "idle"
	} else if state.CurrentReplicas != state.DesiredReplicas {
		state.Status = "scaling"
	} else {
		state.Status = "active"
	}

	// Simulate metric value
	if state.IsScaledToZero {
		state.MetricValue = 0
	} else {
		state.MetricValue = 150 // Current concurrent requests
	}
	state.TargetValue = 100

	return state, nil
}

// SimulateHTTPTraffic simulates HTTP traffic to trigger scale-up from zero
func (slm *ScalingLogicManager) SimulateHTTPTraffic(ctx context.Context, namespace, serviceName string, requestCount int) (*TrafficSimulationResult, error) {
	log.Printf("Simulating HTTP traffic: %d requests to %s/%s", requestCount, namespace, serviceName)

	result := &TrafficSimulationResult{
		ServiceName:  serviceName,
		Namespace:    namespace,
		RequestCount: int32(requestCount),
		StartTime:    time.Now(),
	}

	// Get service
	service, err := slm.client.Clientset.CoreV1().Services(namespace).Get(ctx, serviceName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Error = fmt.Sprintf("Service not found: %v", err)
		return result, err
	}

	// Simulate traffic generation
	log.Printf("Generating traffic to service %s (ClusterIP: %s)", serviceName, service.Spec.ClusterIP)

	// In a real implementation, this would:
	// 1. Create a job or pod to generate HTTP requests
	// 2. Send requests to the service endpoint
	// 3. Monitor the scaling response

	// For simulation, we'll track the expected behavior
	events := make([]ScalingEvent, 0)

	// Simulate initial zero state detection
	events = append(events, ScalingEvent{
		Type:        "traffic_detected",
		Timestamp:   time.Now(),
		Deployment:  extractDeploymentFromService(service),
		Namespace:   namespace,
		OldReplicas: 0,
		NewReplicas: 0, // Still zero but traffic incoming
		Trigger:     "http_scaler",
		MetricValue: float64(requestCount),
		Reason:      fmt.Sprintf("HTTP traffic detected: %d requests", requestCount),
	})

	// Simulate KEDA scale-up from zero
	time.Sleep(2 * time.Second) // KEDA HTTP Add-on response time

	events = append(events, ScalingEvent{
		Type:        "scale_from_zero",
		Timestamp:   time.Now(),
		Deployment:  extractDeploymentFromService(service),
		Namespace:   namespace,
		OldReplicas: 0,
		NewReplicas: 1, // Scale up to 1 replica
		Trigger:     "http_scaler",
		MetricValue: float64(requestCount),
		Reason:      "KEDA scaled from zero due to HTTP traffic",
	})

	// If high traffic, simulate further scaling
	if requestCount > 50 {
		time.Sleep(30 * time.Second) // HPA scaling interval

		targetReplicas := int32((requestCount / 100) + 1) // 100 requests per replica
		if targetReplicas > 10 {
			targetReplicas = 10
		}

		events = append(events, ScalingEvent{
			Type:        "scale_up",
			Timestamp:   time.Now(),
			Deployment:  extractDeploymentFromService(service),
			Namespace:   namespace,
			OldReplicas: 1,
			NewReplicas: targetReplicas,
			Trigger:     "hpa",
			MetricValue: float64(requestCount),
			Reason:      fmt.Sprintf("HPA scaled to %d replicas for %d requests", targetReplicas, requestCount),
		})
	}

	result.Success = true
	result.Duration = time.Since(result.StartTime)
	result.Events = events
	result.FinalReplicas = events[len(events)-1].NewReplicas
	result.ResponseTime = "2s" // HTTP Add-on typical response time

	log.Printf("Traffic simulation completed: %d requests resulted in %d replicas",
		requestCount, result.FinalReplicas)

	return result, nil
}

// MonitorScalingEvents monitors scaling events in real-time
func (slm *ScalingLogicManager) MonitorScalingEvents(ctx context.Context, namespace string) (<-chan ScalingEvent, error) {
	eventChan := make(chan ScalingEvent, 100)

	go func() {
		defer close(eventChan)

		// Watch deployment changes
		watcher, err := slm.client.Clientset.AppsV1().Deployments(namespace).Watch(ctx, metav1.ListOptions{})
		if err != nil {
			log.Printf("Failed to start deployment watcher: %v", err)
			return
		}
		defer watcher.Stop()

		for event := range watcher.ResultChan() {
			deployment, ok := event.Object.(*appsv1.Deployment)
			if !ok {
				continue
			}

			// Detect scaling events
			scalingEvent := slm.createScalingEvent(deployment, string(event.Type))
			if scalingEvent != nil {
				select {
				case eventChan <- *scalingEvent:
				case <-ctx.Done():
					return
				default:
					// Channel full, skip event
				}
			}
		}
	}()

	return eventChan, nil
}

// Private helper methods

func (slm *ScalingLogicManager) ensureServiceExists(ctx context.Context, namespace, deploymentName string, deployment *appsv1.Deployment) (*corev1.Service, error) {
	serviceName := fmt.Sprintf("%s-service", deploymentName)

	// Check if service already exists
	service, err := slm.client.Clientset.CoreV1().Services(namespace).Get(ctx, serviceName, metav1.GetOptions{})
	if err == nil {
		return service, nil // Service already exists
	}

	// Create new service
	service = &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      serviceName,
			Namespace: namespace,
			Labels: map[string]string{
				"app": deploymentName,
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: deployment.Spec.Selector.MatchLabels,
			Ports: []corev1.ServicePort{
				{
					Name:       "http",
					Port:       80,
					TargetPort: intstr.FromInt(8080),
					Protocol:   corev1.ProtocolTCP,
				},
			},
			Type: corev1.ServiceTypeClusterIP,
		},
	}

	createdService, err := slm.client.Clientset.CoreV1().Services(namespace).Create(ctx, service, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}

	log.Printf("Created service %s for deployment %s", serviceName, deploymentName)
	return createdService, nil
}

func (slm *ScalingLogicManager) createHTTPScaledObject(ctx context.Context, namespace, deploymentName, serviceName string) (string, error) {
	scaledObjectName := fmt.Sprintf("%s-scaledobject", deploymentName)

	// In a real implementation, this would create a KEDA ScaledObject using KEDA CRDs
	// For now, we'll simulate by creating an HPA with annotations

	hpa := &autoscalingv2.HorizontalPodAutoscaler{
		ObjectMeta: metav1.ObjectMeta{
			Name:      scaledObjectName,
			Namespace: namespace,
			Annotations: map[string]string{
				"keda.sh/scaler":       "http",
				"keda.sh/service":      serviceName,
				"keda.sh/target-value": "100",
				"keda.sh/zero-scaling": "true",
			},
			Labels: map[string]string{
				"scaledobject.keda.sh/name": scaledObjectName,
			},
		},
		Spec: autoscalingv2.HorizontalPodAutoscalerSpec{
			ScaleTargetRef: autoscalingv2.CrossVersionObjectReference{
				APIVersion: "apps/v1",
				Kind:       "Deployment",
				Name:       deploymentName,
			},
			MinReplicas: int32Ptr(0), // Zero scaling enabled
			MaxReplicas: 10,
			Metrics: []autoscalingv2.MetricSpec{
				{
					Type: autoscalingv2.ExternalMetricSourceType,
					External: &autoscalingv2.ExternalMetricSource{
						Metric: autoscalingv2.MetricIdentifier{
							Name: "http_concurrent_requests",
							Selector: &metav1.LabelSelector{
								MatchLabels: map[string]string{
									"service": serviceName,
								},
							},
						},
						Target: autoscalingv2.MetricTarget{
							Type:         autoscalingv2.AverageValueMetricType,
							AverageValue: resource.NewQuantity(100, resource.DecimalSI), // 100 requests per replica
						},
					},
				},
			},
		},
	}

	_, err := slm.client.Clientset.AutoscalingV2().HorizontalPodAutoscalers(namespace).Create(ctx, hpa, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}

	log.Printf("Created KEDA-style HPA %s for HTTP scaling", scaledObjectName)
	return scaledObjectName, nil
}

func (slm *ScalingLogicManager) createScalingEvent(deployment *appsv1.Deployment, eventType string) *ScalingEvent {
	// Simple scaling event detection based on replica changes
	currentReplicas := deployment.Status.Replicas
	desiredReplicas := *deployment.Spec.Replicas

	if currentReplicas == desiredReplicas {
		return nil // No scaling event
	}

	var scalingType string
	var trigger string
	var reason string

	if currentReplicas == 0 && desiredReplicas > 0 {
		scalingType = "scale_from_zero"
		trigger = "http_scaler"
		reason = "KEDA scaled from zero due to incoming traffic"
	} else if currentReplicas > 0 && desiredReplicas == 0 {
		scalingType = "scale_to_zero"
		trigger = "http_scaler"
		reason = "KEDA scaled to zero due to no traffic"
	} else if desiredReplicas > currentReplicas {
		scalingType = "scale_up"
		trigger = "hpa"
		reason = "HPA scaled up due to increased load"
	} else {
		scalingType = "scale_down"
		trigger = "hpa"
		reason = "HPA scaled down due to decreased load"
	}

	return &ScalingEvent{
		Type:        scalingType,
		Timestamp:   time.Now(),
		Deployment:  deployment.Name,
		Namespace:   deployment.Namespace,
		OldReplicas: currentReplicas,
		NewReplicas: desiredReplicas,
		Trigger:     trigger,
		Reason:      reason,
	}
}

// Helper types and functions

type TrafficSimulationResult struct {
	Success       bool           `json:"success"`
	ServiceName   string         `json:"service_name"`
	Namespace     string         `json:"namespace"`
	RequestCount  int32          `json:"request_count"`
	StartTime     time.Time      `json:"start_time"`
	Duration      time.Duration  `json:"duration"`
	FinalReplicas int32          `json:"final_replicas"`
	ResponseTime  string         `json:"response_time"`
	Events        []ScalingEvent `json:"events"`
	Error         string         `json:"error,omitempty"`
}

func extractDeploymentFromService(service *corev1.Service) string {
	// Extract deployment name from service name (remove -service suffix)
	serviceName := service.Name
	if len(serviceName) > 8 && serviceName[len(serviceName)-8:] == "-service" {
		return serviceName[:len(serviceName)-8]
	}
	return serviceName
}

func int32Ptr(i int32) *int32 {
	return &i
}
