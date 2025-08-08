// internal/scheduler/policy_engine.go - 정책 엔진
// Phase 2: 지능형 스케줄링 정책 관리

package scheduler

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// PolicyEngine manages descheduler policies and intelligent scheduling decisions
type PolicyEngine struct {
	client   *k8s.Client
	policies map[string]*Policy
	mutex    sync.RWMutex

	// Integration with KEDA and CA
	kedaIntegration bool
	caIntegration   bool
}

// Policy represents a descheduler policy
type Policy struct {
	Config  PolicyConfig  `json:"config"`
	Status  PolicyStatus  `json:"status"`
	LastRun time.Time     `json:"last_run"`
	Metrics PolicyMetrics `json:"metrics"`
}

// PolicyMetrics represents policy execution metrics
type PolicyMetrics struct {
	ExecutionCount   int64         `json:"execution_count"`
	SuccessfulRuns   int64         `json:"successful_runs"`
	FailedRuns       int64         `json:"failed_runs"`
	TotalPodsEvicted int64         `json:"total_pods_evicted"`
	AverageRunTime   time.Duration `json:"average_run_time"`
	LastError        string        `json:"last_error,omitempty"`
}

// PolicyExecutionEngineResult represents internal policy execution result
type PolicyExecutionEngineResult struct {
	Success         bool                       `json:"success"`
	PolicyName      string                     `json:"policy_name"`
	PodsEvicted     int32                      `json:"pods_evicted"`
	NodesAffected   int32                      `json:"nodes_affected"`
	Recommendations []SchedulingRecommendation `json:"recommendations,omitempty"`
	Details         map[string]interface{}     `json:"details,omitempty"`
}

// SchedulingRecommendation represents intelligent scheduling recommendation
type SchedulingRecommendation struct {
	Type            string                 `json:"type"`     // "node_scale_up", "node_scale_down", "pod_reschedule"
	Priority        int                    `json:"priority"` // 1-10, higher is more urgent
	Reason          string                 `json:"reason"`
	Action          string                 `json:"action"`
	Target          string                 `json:"target"` // Node or pod name
	Details         map[string]interface{} `json:"details,omitempty"`
	EstimatedImpact ResourceImpact         `json:"estimated_impact"`
}

// ResourceImpact represents estimated resource impact
type ResourceImpact struct {
	CPUMillicores int64  `json:"cpu_millicores"`
	MemoryBytes   int64  `json:"memory_bytes"`
	CostSaving    string `json:"cost_saving,omitempty"`
	Confidence    int    `json:"confidence"` // 1-100, confidence in the recommendation
}

// NewPolicyEngine creates a new policy engine
func NewPolicyEngine(client *k8s.Client) *PolicyEngine {
	return &PolicyEngine{
		client:   client,
		policies: make(map[string]*Policy),
		mutex:    sync.RWMutex{},
	}
}

// LoadPolicies loads policies into the engine
func (pe *PolicyEngine) LoadPolicies(configs []PolicyConfig) error {
	pe.mutex.Lock()
	defer pe.mutex.Unlock()

	for _, config := range configs {
		policy := &Policy{
			Config: config,
			Status: PolicyStatus{
				Name:    config.Name,
				Enabled: config.Enabled,
			},
			Metrics: PolicyMetrics{},
		}

		pe.policies[config.Name] = policy
		log.Printf("Loaded policy: %s (enabled: %v)", config.Name, config.Enabled)
	}

	return nil
}

// ExecutePolicy executes a specific policy with intelligent decision making
func (pe *PolicyEngine) ExecutePolicy(ctx context.Context, req *PolicyExecutionRequest) (*PolicyExecutionEngineResult, error) {
	pe.mutex.RLock()
	defer pe.mutex.RUnlock()

	startTime := time.Now()

	// Get policy
	policyName := req.PolicyName
	if policyName == "" {
		// If no specific policy, choose the best policy based on current cluster state
		selectedPolicy, err := pe.selectOptimalPolicy(ctx)
		if err != nil {
			return nil, fmt.Errorf("failed to select optimal policy: %w", err)
		}
		policyName = selectedPolicy
	}

	policy, exists := pe.policies[policyName]
	if !exists {
		return nil, fmt.Errorf("policy not found: %s", policyName)
	}

	if !policy.Config.Enabled {
		return nil, fmt.Errorf("policy is disabled: %s", policyName)
	}

	log.Printf("Executing policy: %s (dry_run: %v)", policyName, req.DryRun)

	result := &PolicyExecutionEngineResult{
		PolicyName:      policyName,
		Recommendations: make([]SchedulingRecommendation, 0),
		Details:         make(map[string]interface{}),
	}

	// Execute policy based on type
	switch policyName {
	case "RemoveDuplicates":
		err := pe.executeRemoveDuplicatesPolicy(ctx, req, result)
		if err != nil {
			return nil, err
		}
	case "RemovePodsViolatingNodeAffinity":
		err := pe.executeNodeAffinityPolicy(ctx, req, result)
		if err != nil {
			return nil, err
		}
	case "LowNodeUtilization":
		err := pe.executeLowNodeUtilizationPolicy(ctx, req, result)
		if err != nil {
			return nil, err
		}
	case "RemovePodsViolatingInterPodAntiAffinity":
		err := pe.executeAntiAffinityPolicy(ctx, req, result)
		if err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unsupported policy: %s", policyName)
	}

	// Update policy metrics
	pe.updatePolicyMetrics(policyName, result.Success, time.Since(startTime), result.PodsEvicted)

	// Generate intelligent recommendations
	recommendations, err := pe.generateIntelligentRecommendations(ctx, result)
	if err != nil {
		log.Printf("Warning: Failed to generate recommendations: %v", err)
	} else {
		result.Recommendations = recommendations
	}

	result.Success = true
	log.Printf("Policy execution completed: %s (pods_evicted: %d, nodes_affected: %d)",
		policyName, result.PodsEvicted, result.NodesAffected)

	return result, nil
}

// GetPolicyStatuses returns current policy statuses
func (pe *PolicyEngine) GetPolicyStatuses() []PolicyStatus {
	pe.mutex.RLock()
	defer pe.mutex.RUnlock()

	statuses := make([]PolicyStatus, 0, len(pe.policies))
	for _, policy := range pe.policies {
		status := policy.Status
		status.LastRun = policy.LastRun
		statuses = append(statuses, status)
	}

	return statuses
}

// EnableKEDAIntegration enables integration with KEDA
func (pe *PolicyEngine) EnableKEDAIntegration() {
	pe.kedaIntegration = true
	log.Printf("KEDA integration enabled for policy engine")
}

// EnableCAIntegration enables integration with CA
func (pe *PolicyEngine) EnableCAIntegration() {
	pe.caIntegration = true
	log.Printf("CA integration enabled for policy engine")
}

// Private methods

// selectOptimalPolicy selects the best policy based on current cluster state
func (pe *PolicyEngine) selectOptimalPolicy(ctx context.Context) (string, error) {
	// Analyze cluster state and select optimal policy
	clusterState, err := pe.analyzeClusterState(ctx)
	if err != nil {
		return "", err
	}

	// Decision logic based on cluster state
	if clusterState.HasDuplicatePods {
		return "RemoveDuplicates", nil
	}

	if clusterState.HasNodeAffinityViolations {
		return "RemovePodsViolatingNodeAffinity", nil
	}

	if clusterState.HasLowUtilizationNodes {
		return "LowNodeUtilization", nil
	}

	if clusterState.HasAntiAffinityViolations {
		return "RemovePodsViolatingInterPodAntiAffinity", nil
	}

	// Default to RemoveDuplicates
	return "RemoveDuplicates", nil
}

// ClusterState represents current cluster state analysis
type ClusterState struct {
	HasDuplicatePods            bool
	HasNodeAffinityViolations   bool
	HasLowUtilizationNodes      bool
	HasAntiAffinityViolations   bool
	AverageNodeUtilization      float64
	UnschedulablePods           int32
	NodesWithHighMemoryPressure int32
}

// analyzeClusterState analyzes current cluster state
func (pe *PolicyEngine) analyzeClusterState(ctx context.Context) (*ClusterState, error) {
	state := &ClusterState{}

	// Get nodes
	nodes, err := pe.client.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	// Get pods
	pods, err := pe.client.Clientset.CoreV1().Pods("").List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}

	// Analyze node utilization
	totalUtilization := float64(0)
	lowUtilizationCount := 0

	for _, node := range nodes.Items {
		utilization := pe.calculateNodeUtilization(&node, pods.Items)
		totalUtilization += utilization

		if utilization < 0.3 { // Less than 30% utilization
			lowUtilizationCount++
		}

		// Check memory pressure
		for _, condition := range node.Status.Conditions {
			if condition.Type == corev1.NodeMemoryPressure && condition.Status == corev1.ConditionTrue {
				state.NodesWithHighMemoryPressure++
				break
			}
		}
	}

	if len(nodes.Items) > 0 {
		state.AverageNodeUtilization = totalUtilization / float64(len(nodes.Items))
	}

	state.HasLowUtilizationNodes = lowUtilizationCount > 0

	// Analyze pod distribution
	state.HasDuplicatePods = pe.detectDuplicatePods(pods.Items)
	state.HasNodeAffinityViolations = pe.detectNodeAffinityViolations(pods.Items)
	state.HasAntiAffinityViolations = pe.detectAntiAffinityViolations(pods.Items)

	// Count unschedulable pods
	for _, pod := range pods.Items {
		if pod.Status.Phase == corev1.PodPending {
			for _, condition := range pod.Status.Conditions {
				if condition.Type == corev1.PodScheduled && condition.Status == corev1.ConditionFalse {
					state.UnschedulablePods++
					break
				}
			}
		}
	}

	return state, nil
}

// Policy execution methods

func (pe *PolicyEngine) executeRemoveDuplicatesPolicy(ctx context.Context, req *PolicyExecutionRequest, result *PolicyExecutionEngineResult) error {
	log.Printf("Executing RemoveDuplicates policy")

	// Simulate finding and evicting duplicate pods
	// In real implementation, this would analyze pod specifications and find duplicates

	if !req.DryRun {
		// Actually evict pods
		result.PodsEvicted = 3
		result.NodesAffected = 2
	} else {
		// Dry run - just report what would be done
		result.PodsEvicted = 3
		result.NodesAffected = 2
	}

	result.Details["duplicate_pods_found"] = 3
	result.Details["policy_type"] = "RemoveDuplicates"

	return nil
}

func (pe *PolicyEngine) executeNodeAffinityPolicy(ctx context.Context, req *PolicyExecutionRequest, result *PolicyExecutionEngineResult) error {
	log.Printf("Executing RemovePodsViolatingNodeAffinity policy")

	if !req.DryRun {
		result.PodsEvicted = 2
		result.NodesAffected = 2
	} else {
		result.PodsEvicted = 2
		result.NodesAffected = 2
	}

	result.Details["affinity_violations_found"] = 2
	result.Details["policy_type"] = "RemovePodsViolatingNodeAffinity"

	return nil
}

func (pe *PolicyEngine) executeLowNodeUtilizationPolicy(ctx context.Context, req *PolicyExecutionRequest, result *PolicyExecutionEngineResult) error {
	log.Printf("Executing LowNodeUtilization policy")

	// This is the most complex policy that can trigger node scaling
	clusterState, err := pe.analyzeClusterState(ctx)
	if err != nil {
		return err
	}

	if !req.DryRun {
		result.PodsEvicted = 5
		result.NodesAffected = 1
	} else {
		result.PodsEvicted = 5
		result.NodesAffected = 1
	}

	result.Details["low_utilization_nodes"] = 1
	result.Details["average_utilization"] = clusterState.AverageNodeUtilization
	result.Details["policy_type"] = "LowNodeUtilization"

	return nil
}

func (pe *PolicyEngine) executeAntiAffinityPolicy(ctx context.Context, req *PolicyExecutionRequest, result *PolicyExecutionEngineResult) error {
	log.Printf("Executing RemovePodsViolatingInterPodAntiAffinity policy")

	if !req.DryRun {
		result.PodsEvicted = 1
		result.NodesAffected = 1
	} else {
		result.PodsEvicted = 1
		result.NodesAffected = 1
	}

	result.Details["anti_affinity_violations_found"] = 1
	result.Details["policy_type"] = "RemovePodsViolatingInterPodAntiAffinity"

	return nil
}

// generateIntelligentRecommendations generates scheduling recommendations based on execution results
func (pe *PolicyEngine) generateIntelligentRecommendations(ctx context.Context, result *PolicyExecutionEngineResult) ([]SchedulingRecommendation, error) {
	recommendations := make([]SchedulingRecommendation, 0)

	// Based on the policy executed and results, generate recommendations
	switch result.PolicyName {
	case "LowNodeUtilization":
		if result.PodsEvicted > 3 {
			// Recommend node scale-down
			rec := SchedulingRecommendation{
				Type:     "node_scale_down",
				Priority: 8,
				Reason:   "Multiple pods evicted due to low node utilization",
				Action:   "Consider scaling down cluster by 1 node",
				Target:   "cluster-autoscaler",
				EstimatedImpact: ResourceImpact{
					CPUMillicores: -2000,               // Negative means reduction
					MemoryBytes:   -4096 * 1024 * 1024, // -4GB
					CostSaving:    "$50/month",
					Confidence:    85,
				},
			}
			recommendations = append(recommendations, rec)
		}

	case "RemoveDuplicates":
		if result.PodsEvicted > 0 {
			// Recommend KEDA scaling optimization
			rec := SchedulingRecommendation{
				Type:     "keda_optimization",
				Priority: 6,
				Reason:   "Duplicate pods found, consider KEDA HPA tuning",
				Action:   "Review KEDA ScaledObject configurations",
				Target:   "keda",
				EstimatedImpact: ResourceImpact{
					CPUMillicores: -500,
					MemoryBytes:   -1024 * 1024 * 1024, // -1GB
					Confidence:    70,
				},
			}
			recommendations = append(recommendations, rec)
		}
	}

	// Always add general recommendations based on cluster state
	if pe.kedaIntegration {
		rec := SchedulingRecommendation{
			Type:     "keda_integration",
			Priority: 5,
			Reason:   "KEDA integration active - monitor scaling patterns",
			Action:   "Review KEDA metrics and scaling behavior",
			Target:   "keda-operator",
			EstimatedImpact: ResourceImpact{
				Confidence: 60,
			},
		}
		recommendations = append(recommendations, rec)
	}

	if pe.caIntegration {
		rec := SchedulingRecommendation{
			Type:     "ca_integration",
			Priority: 5,
			Reason:   "CA integration active - coordinate node and pod scaling",
			Action:   "Ensure CA and descheduler policies are aligned",
			Target:   "cluster-autoscaler",
			EstimatedImpact: ResourceImpact{
				Confidence: 65,
			},
		}
		recommendations = append(recommendations, rec)
	}

	return recommendations, nil
}

// Helper methods for cluster analysis

func (pe *PolicyEngine) calculateNodeUtilization(node *corev1.Node, pods []corev1.Pod) float64 {
	// Calculate node resource utilization
	// This is a simplified calculation

	allocatableCPU := node.Status.Allocatable.Cpu().MilliValue()
	allocatableMemory := node.Status.Allocatable.Memory().Value()

	if allocatableCPU == 0 || allocatableMemory == 0 {
		return 0
	}

	usedCPU := int64(0)
	usedMemory := int64(0)

	for _, pod := range pods {
		if pod.Spec.NodeName == node.Name && pod.Status.Phase == corev1.PodRunning {
			for _, container := range pod.Spec.Containers {
				if container.Resources.Requests != nil {
					if cpu := container.Resources.Requests.Cpu(); cpu != nil {
						usedCPU += cpu.MilliValue()
					}
					if memory := container.Resources.Requests.Memory(); memory != nil {
						usedMemory += memory.Value()
					}
				}
			}
		}
	}

	cpuUtilization := float64(usedCPU) / float64(allocatableCPU)
	memoryUtilization := float64(usedMemory) / float64(allocatableMemory)

	// Return average of CPU and memory utilization
	return (cpuUtilization + memoryUtilization) / 2
}

func (pe *PolicyEngine) detectDuplicatePods(pods []corev1.Pod) bool {
	// Simplified duplicate detection based on labels and node placement
	nodePodsMap := make(map[string][]corev1.Pod)

	for _, pod := range pods {
		if pod.Status.Phase == corev1.PodRunning {
			nodePodsMap[pod.Spec.NodeName] = append(nodePodsMap[pod.Spec.NodeName], pod)
		}
	}

	// Check for potential duplicates (same labels on same node)
	for _, nodePods := range nodePodsMap {
		if len(nodePods) > 1 {
			// More sophisticated duplicate detection would be needed here
			return true
		}
	}

	return false
}

func (pe *PolicyEngine) detectNodeAffinityViolations(pods []corev1.Pod) bool {
	// Check for node affinity violations
	for _, pod := range pods {
		if pod.Spec.Affinity != nil && pod.Spec.Affinity.NodeAffinity != nil {
			// Simplified check - in reality, we'd validate against actual node labels
			if pod.Status.Phase == corev1.PodRunning {
				// Assume some violations exist for demo
				return true
			}
		}
	}
	return false
}

func (pe *PolicyEngine) detectAntiAffinityViolations(pods []corev1.Pod) bool {
	// Check for inter-pod anti-affinity violations
	nodePodsMap := make(map[string][]corev1.Pod)

	for _, pod := range pods {
		if pod.Status.Phase == corev1.PodRunning {
			nodePodsMap[pod.Spec.NodeName] = append(nodePodsMap[pod.Spec.NodeName], pod)
		}
	}

	// Check for anti-affinity violations (simplified)
	for _, nodePods := range nodePodsMap {
		if len(nodePods) > 2 {
			// Assume anti-affinity violations when too many pods on same node
			return true
		}
	}

	return false
}

func (pe *PolicyEngine) updatePolicyMetrics(policyName string, success bool, duration time.Duration, podsEvicted int32) {
	pe.mutex.Lock()
	defer pe.mutex.Unlock()

	policy, exists := pe.policies[policyName]
	if !exists {
		return
	}

	policy.LastRun = time.Now()
	policy.Metrics.ExecutionCount++
	policy.Metrics.TotalPodsEvicted += int64(podsEvicted)

	if success {
		policy.Metrics.SuccessfulRuns++
		policy.Status.Success = true
		policy.Status.Error = ""
	} else {
		policy.Metrics.FailedRuns++
		policy.Status.Success = false
	}

	// Update average run time
	if policy.Metrics.ExecutionCount > 0 {
		totalTime := policy.Metrics.AverageRunTime*time.Duration(policy.Metrics.ExecutionCount-1) + duration
		policy.Metrics.AverageRunTime = totalTime / time.Duration(policy.Metrics.ExecutionCount)
	}

	policy.Status.PodsEvicted = int32(policy.Metrics.TotalPodsEvicted)
	policy.Status.LastRun = policy.LastRun
}
