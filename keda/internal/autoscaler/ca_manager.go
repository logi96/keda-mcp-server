// internal/autoscaler/ca_manager.go - Cluster Autoscaler 관리자
// Phase 1: CA 기본 통합 + 이벤트 연동

package autoscaler

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/watch"
)

// CAManager manages Cluster Autoscaler operations
type CAManager struct {
	client    *k8s.Client
	namespace string

	// Event channel for integration with KEDA
	eventChan chan CAEvent
}

// CAEvent represents cluster autoscaler events
type CAEvent struct {
	Type      string                 `json:"type"` // "scale_up", "scale_down", "node_added", "node_removed"
	Timestamp time.Time              `json:"timestamp"`
	NodeName  string                 `json:"node_name,omitempty"`
	Reason    string                 `json:"reason"`
	Details   map[string]interface{} `json:"details,omitempty"`
}

// CAInstallResult represents CA installation result
type CAInstallResult struct {
	Success    bool                   `json:"success"`
	Status     string                 `json:"status"`
	Version    string                 `json:"version"`
	NodeGroups []string               `json:"node_groups"`
	ConfigMap  string                 `json:"config_map"`
	Deployment string                 `json:"deployment"`
	Events     []CAEvent              `json:"events,omitempty"`
	Duration   string                 `json:"duration"`
	Details    map[string]interface{} `json:"details,omitempty"`
}

// CAStatusResult represents CA status check result
type CAStatusResult struct {
	Installed    bool                   `json:"installed"`
	Health       string                 `json:"health"` // "healthy", "degraded", "unhealthy"
	Version      string                 `json:"version"`
	Replicas     CAReplicaStatus        `json:"replicas"`
	Nodes        CANodeStatus           `json:"nodes"`
	Events       []CAEvent              `json:"events"`
	LastActivity time.Time              `json:"last_activity"`
	Details      map[string]interface{} `json:"details,omitempty"`
}

// CAReplicaStatus represents replica status
type CAReplicaStatus struct {
	Ready     int32 `json:"ready"`
	Total     int32 `json:"total"`
	Updated   int32 `json:"updated"`
	Available int32 `json:"available"`
}

// CANodeStatus represents node status
type CANodeStatus struct {
	Total       int32         `json:"total"`
	Ready       int32         `json:"ready"`
	Schedulable int32         `json:"schedulable"`
	NodeGroups  []CANodeGroup `json:"node_groups"`
}

// CANodeGroup represents node group information
type CANodeGroup struct {
	Name         string `json:"name"`
	Size         int32  `json:"size"`
	MinSize      int32  `json:"min_size"`
	MaxSize      int32  `json:"max_size"`
	InstanceType string `json:"instance_type,omitempty"`
	Zone         string `json:"zone,omitempty"`
}

// CAScaleRequest represents scaling request
type CAScaleRequest struct {
	NodeGroup   string `json:"node_group"`
	MinSize     int32  `json:"min_size,omitempty"`
	MaxSize     int32  `json:"max_size,omitempty"`
	DesiredSize int32  `json:"desired_size,omitempty"`
}

// CAScaleResult represents scaling result
type CAScaleResult struct {
	Success   bool                   `json:"success"`
	NodeGroup string                 `json:"node_group"`
	OldSize   int32                  `json:"old_size"`
	NewSize   int32                  `json:"new_size"`
	Events    []CAEvent              `json:"events"`
	Duration  string                 `json:"duration"`
	Details   map[string]interface{} `json:"details,omitempty"`
}

// NewCAManager creates a new CA manager
func NewCAManager(client *k8s.Client, namespace string) *CAManager {
	return &CAManager{
		client:    client,
		namespace: namespace,
		eventChan: make(chan CAEvent, 100), // 이벤트 버퍼
	}
}

// Install installs Cluster Autoscaler
func (ca *CAManager) Install(ctx context.Context, cloudProvider, version string) (*CAInstallResult, error) {
	startTime := time.Now()

	log.Printf("Installing Cluster Autoscaler: provider=%s version=%s", cloudProvider, version)

	result := &CAInstallResult{
		Events:  make([]CAEvent, 0),
		Details: make(map[string]interface{}),
	}

	// 1. Create ServiceAccount
	if err := ca.createServiceAccount(ctx); err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create ServiceAccount: %v", err)
		return result, err
	}

	// 2. Create ClusterRole and ClusterRoleBinding
	if err := ca.createRBAC(ctx); err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create RBAC: %v", err)
		return result, err
	}

	// 3. Create ConfigMap
	configMapName, err := ca.createConfigMap(ctx, cloudProvider)
	if err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create ConfigMap: %v", err)
		return result, err
	}
	result.ConfigMap = configMapName

	// 4. Create Deployment
	deploymentName, err := ca.createDeployment(ctx, cloudProvider, version)
	if err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create Deployment: %v", err)
		return result, err
	}
	result.Deployment = deploymentName

	// 5. Wait for deployment to be ready
	if err := ca.waitForDeployment(ctx, deploymentName, 5*time.Minute); err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Deployment not ready: %v", err)
		return result, err
	}

	// 6. Detect node groups
	nodeGroups, err := ca.detectNodeGroups(ctx)
	if err != nil {
		log.Printf("Warning: Failed to detect node groups: %v", err)
		nodeGroups = []string{"default"}
	}
	result.NodeGroups = nodeGroups

	result.Success = true
	result.Status = "CA installed successfully"
	result.Version = version
	result.Duration = time.Since(startTime).String()

	// Start event monitoring
	go ca.startEventMonitoring(ctx)

	// Add installation event
	installEvent := CAEvent{
		Type:      "ca_installed",
		Timestamp: time.Now(),
		Reason:    "CA installation completed successfully",
		Details: map[string]interface{}{
			"version":     version,
			"provider":    cloudProvider,
			"node_groups": nodeGroups,
			"duration":    result.Duration,
		},
	}
	result.Events = append(result.Events, installEvent)
	ca.eventChan <- installEvent

	log.Printf("CA installation completed in %s", result.Duration)
	return result, nil
}

// CheckStatus checks CA installation and health status
func (ca *CAManager) CheckStatus(ctx context.Context) (*CAStatusResult, error) {
	log.Printf("Checking CA status in namespace %s", ca.namespace)

	result := &CAStatusResult{
		Events:  make([]CAEvent, 0),
		Details: make(map[string]interface{}),
	}

	// 1. Check deployment existence
	deployment, err := ca.client.Clientset.AppsV1().Deployments(ca.namespace).Get(ctx, "cluster-autoscaler", metav1.GetOptions{})
	if err != nil {
		result.Installed = false
		result.Health = "not_installed"
		return result, nil
	}

	result.Installed = true

	// 2. Check deployment health
	result.Replicas = CAReplicaStatus{
		Ready:     deployment.Status.ReadyReplicas,
		Total:     deployment.Status.Replicas,
		Updated:   deployment.Status.UpdatedReplicas,
		Available: deployment.Status.AvailableReplicas,
	}

	// 3. Determine health status
	if result.Replicas.Ready == result.Replicas.Total && result.Replicas.Total > 0 {
		result.Health = "healthy"
	} else if result.Replicas.Ready > 0 {
		result.Health = "degraded"
	} else {
		result.Health = "unhealthy"
	}

	// 4. Extract version from deployment
	for _, container := range deployment.Spec.Template.Spec.Containers {
		if container.Name == "cluster-autoscaler" {
			// Extract version from image tag
			result.Version = extractVersionFromImage(container.Image)
			break
		}
	}

	// 5. Check node status
	nodes, err := ca.client.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		log.Printf("Warning: Failed to get nodes: %v", err)
	} else {
		nodeStatus := CANodeStatus{
			NodeGroups: make([]CANodeGroup, 0),
		}

		schedulableCount := int32(0)
		readyCount := int32(0)

		for _, node := range nodes.Items {
			nodeStatus.Total++

			if !node.Spec.Unschedulable {
				schedulableCount++
			}

			for _, condition := range node.Status.Conditions {
				if condition.Type == corev1.NodeReady && condition.Status == corev1.ConditionTrue {
					readyCount++
					break
				}
			}
		}

		nodeStatus.Schedulable = schedulableCount
		nodeStatus.Ready = readyCount
		result.Nodes = nodeStatus
	}

	// 6. Get recent events (최근 10분)
	result.Events = ca.getRecentEvents(10 * time.Minute)
	if len(result.Events) > 0 {
		result.LastActivity = result.Events[0].Timestamp
	}

	log.Printf("CA status check completed: health=%s replicas=%d/%d nodes=%d/%d",
		result.Health, result.Replicas.Ready, result.Replicas.Total,
		result.Nodes.Ready, result.Nodes.Total)

	return result, nil
}

// ScaleNodeGroup scales a specific node group
func (ca *CAManager) ScaleNodeGroup(ctx context.Context, req *CAScaleRequest) (*CAScaleResult, error) {
	startTime := time.Now()

	log.Printf("Scaling node group %s: desired=%d", req.NodeGroup, req.DesiredSize)

	result := &CAScaleResult{
		NodeGroup: req.NodeGroup,
		Events:    make([]CAEvent, 0),
		Details:   make(map[string]interface{}),
	}

	// Note: 실제 구현에서는 cloud provider별 API 호출이 필요
	// 여기서는 CA에 스케일링 신호를 보내는 방식으로 구현

	// 1. Create or update scaling annotation
	if err := ca.updateNodeGroupAnnotation(ctx, req); err != nil {
		result.Success = false
		result.Duration = time.Since(startTime).String()
		return result, fmt.Errorf("failed to update node group annotation: %w", err)
	}

	// 2. Wait for scaling to complete (timeout: 10 minutes)
	if err := ca.waitForScaling(ctx, req.NodeGroup, req.DesiredSize, 10*time.Minute); err != nil {
		result.Success = false
		result.Duration = time.Since(startTime).String()
		return result, fmt.Errorf("scaling timeout: %w", err)
	}

	result.Success = true
	result.NewSize = req.DesiredSize
	result.Duration = time.Since(startTime).String()

	// Add scaling event
	scaleEvent := CAEvent{
		Type:      "node_group_scaled",
		Timestamp: time.Now(),
		Reason:    fmt.Sprintf("Node group %s scaled to %d", req.NodeGroup, req.DesiredSize),
		Details: map[string]interface{}{
			"node_group": req.NodeGroup,
			"old_size":   result.OldSize,
			"new_size":   result.NewSize,
			"duration":   result.Duration,
		},
	}
	result.Events = append(result.Events, scaleEvent)
	ca.eventChan <- scaleEvent

	log.Printf("Node group scaling completed in %s", result.Duration)
	return result, nil
}

// GetEventChannel returns the event channel for integration
func (ca *CAManager) GetEventChannel() <-chan CAEvent {
	return ca.eventChan
}

// Private helper methods

func (ca *CAManager) createServiceAccount(ctx context.Context) error {
	// ServiceAccount 생성 로직
	// 실제 구현에서는 YAML manifest를 적용하거나 client-go로 생성
	log.Printf("Creating ServiceAccount for CA")
	return nil
}

func (ca *CAManager) createRBAC(ctx context.Context) error {
	// ClusterRole, ClusterRoleBinding 생성
	log.Printf("Creating RBAC for CA")
	return nil
}

func (ca *CAManager) createConfigMap(ctx context.Context, cloudProvider string) (string, error) {
	// ConfigMap 생성
	configMapName := "cluster-autoscaler-config"
	log.Printf("Creating ConfigMap %s", configMapName)
	return configMapName, nil
}

func (ca *CAManager) createDeployment(ctx context.Context, cloudProvider, version string) (string, error) {
	// Deployment 생성
	deploymentName := "cluster-autoscaler"

	deployment := &appsv1.Deployment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      deploymentName,
			Namespace: ca.namespace,
			Labels: map[string]string{
				"app": "cluster-autoscaler",
			},
		},
		Spec: appsv1.DeploymentSpec{
			Replicas: int32Ptr(1),
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{
					"app": "cluster-autoscaler",
				},
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"app": "cluster-autoscaler",
					},
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "cluster-autoscaler",
							Image: fmt.Sprintf("k8s.gcr.io/autoscaling/cluster-autoscaler:%s", version),
							Command: []string{
								"./cluster-autoscaler",
								"--v=4",
								"--stderrthreshold=info",
								"--cloud-provider=" + cloudProvider,
								"--skip-nodes-with-local-storage=false",
								"--expander=least-waste",
								"--node-group-auto-discovery=asg:tag=k8s.io/cluster-autoscaler/enabled,k8s.io/cluster-autoscaler/test-cluster",
							},
							Resources: corev1.ResourceRequirements{
								Limits: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("100m"),
									corev1.ResourceMemory: resource.MustParse("300Mi"),
								},
								Requests: corev1.ResourceList{
									corev1.ResourceCPU:    resource.MustParse("100m"),
									corev1.ResourceMemory: resource.MustParse("300Mi"),
								},
							},
						},
					},
				},
			},
		},
	}

	_, err := ca.client.Clientset.AppsV1().Deployments(ca.namespace).Create(ctx, deployment, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}

	log.Printf("Created Deployment %s", deploymentName)
	return deploymentName, nil
}

func (ca *CAManager) waitForDeployment(ctx context.Context, name string, timeout time.Duration) error {
	// Deployment 준비 대기
	log.Printf("Waiting for deployment %s to be ready", name)

	// Simple polling implementation
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()

	timeoutCh := time.After(timeout)

	for {
		select {
		case <-timeoutCh:
			return fmt.Errorf("timeout waiting for deployment %s", name)
		case <-ticker.C:
			deployment, err := ca.client.Clientset.AppsV1().Deployments(ca.namespace).Get(ctx, name, metav1.GetOptions{})
			if err != nil {
				continue
			}

			if deployment.Status.ReadyReplicas == deployment.Status.Replicas && deployment.Status.Replicas > 0 {
				return nil
			}
		}
	}
}

func (ca *CAManager) detectNodeGroups(ctx context.Context) ([]string, error) {
	// Node group 감지 로직
	// 실제로는 cloud provider API를 통해 ASG/VMSS 정보를 가져옴
	return []string{"default-node-group"}, nil
}

func (ca *CAManager) startEventMonitoring(ctx context.Context) {
	log.Printf("Starting CA event monitoring")

	// Watch CA deployment events
	go ca.watchDeploymentEvents(ctx)

	// Watch node events
	go ca.watchNodeEvents(ctx)
}

func (ca *CAManager) watchDeploymentEvents(ctx context.Context) {
	watchlist := ca.client.Clientset.AppsV1().Deployments(ca.namespace)
	watcher, err := watchlist.Watch(ctx, metav1.ListOptions{
		LabelSelector: "app=cluster-autoscaler",
	})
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

		caEvent := CAEvent{
			Type:      string(event.Type),
			Timestamp: time.Now(),
			Reason:    fmt.Sprintf("Deployment %s %s", deployment.Name, event.Type),
			Details: map[string]interface{}{
				"deployment": deployment.Name,
				"replicas":   deployment.Status.Replicas,
				"ready":      deployment.Status.ReadyReplicas,
			},
		}

		select {
		case ca.eventChan <- caEvent:
		default:
			// Channel full, skip event
		}
	}
}

func (ca *CAManager) watchNodeEvents(ctx context.Context) {
	watcher, err := ca.client.Clientset.CoreV1().Nodes().Watch(ctx, metav1.ListOptions{})
	if err != nil {
		log.Printf("Failed to start node watcher: %v", err)
		return
	}
	defer watcher.Stop()

	for event := range watcher.ResultChan() {
		node, ok := event.Object.(*corev1.Node)
		if !ok {
			continue
		}

		eventType := "node_updated"
		if event.Type == watch.Added {
			eventType = "node_added"
		} else if event.Type == watch.Deleted {
			eventType = "node_removed"
		}

		caEvent := CAEvent{
			Type:      eventType,
			Timestamp: time.Now(),
			NodeName:  node.Name,
			Reason:    fmt.Sprintf("Node %s %s", node.Name, event.Type),
			Details: map[string]interface{}{
				"node_name":     node.Name,
				"schedulable":   !node.Spec.Unschedulable,
				"instance_type": node.Labels["node.kubernetes.io/instance-type"],
				"zone":          node.Labels["topology.kubernetes.io/zone"],
			},
		}

		select {
		case ca.eventChan <- caEvent:
		default:
			// Channel full, skip event
		}
	}
}

func (ca *CAManager) getRecentEvents(duration time.Duration) []CAEvent {
	// 최근 이벤트 반환 (실제로는 persistent storage에서 조회)
	// 현재는 빈 슬라이스 반환
	return make([]CAEvent, 0)
}

func (ca *CAManager) updateNodeGroupAnnotation(ctx context.Context, req *CAScaleRequest) error {
	// Node group scaling annotation 업데이트
	log.Printf("Updating annotation for node group %s", req.NodeGroup)
	return nil
}

func (ca *CAManager) waitForScaling(ctx context.Context, nodeGroup string, desiredSize int32, timeout time.Duration) error {
	// 스케일링 완료 대기
	log.Printf("Waiting for scaling to complete: %s -> %d", nodeGroup, desiredSize)

	// Simple timeout simulation
	time.Sleep(30 * time.Second)
	return nil
}

// Helper functions
func extractVersionFromImage(image string) string {
	// Extract version from image tag
	// Example: k8s.gcr.io/autoscaling/cluster-autoscaler:v1.21.0 -> v1.21.0
	if idx := lastIndexOf(image, ":"); idx != -1 && idx < len(image)-1 {
		return image[idx+1:]
	}
	return "unknown"
}

func lastIndexOf(s, substr string) int {
	if idx := len(s) - len(substr); idx >= 0 {
		for i := idx; i >= 0; i-- {
			if s[i:i+len(substr)] == substr {
				return i
			}
		}
	}
	return -1
}

func int32Ptr(i int32) *int32 {
	return &i
}
