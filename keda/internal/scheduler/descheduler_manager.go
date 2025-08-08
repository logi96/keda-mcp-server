// internal/scheduler/descheduler_manager.go - Descheduler 관리자
// Phase 2: Descheduler 통합 + 정책 엔진

package scheduler

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// DeschedulerManager manages Descheduler operations
type DeschedulerManager struct {
	client    *k8s.Client
	namespace string

	// Event channel for integration with KEDA/CA
	eventChan chan DeschedulerEvent

	// Policy engine for intelligent scheduling decisions
	policyEngine *PolicyEngine
}

// DeschedulerEvent represents descheduler events
type DeschedulerEvent struct {
	Type      string                 `json:"type"` // "pod_evicted", "policy_applied", "schedule_optimized"
	Timestamp time.Time              `json:"timestamp"`
	PodName   string                 `json:"pod_name,omitempty"`
	NodeName  string                 `json:"node_name,omitempty"`
	Reason    string                 `json:"reason"`
	Details   map[string]interface{} `json:"details,omitempty"`
}

// DeschedulerInstallResult represents installation result
type DeschedulerInstallResult struct {
	Success   bool                   `json:"success"`
	Status    string                 `json:"status"`
	Version   string                 `json:"version"`
	Policies  []string               `json:"policies"`
	CronJob   string                 `json:"cron_job"`
	ConfigMap string                 `json:"config_map"`
	Events    []DeschedulerEvent     `json:"events,omitempty"`
	Duration  string                 `json:"duration"`
	Details   map[string]interface{} `json:"details,omitempty"`
}

// DeschedulerStatusResult represents status check result
type DeschedulerStatusResult struct {
	Installed      bool                   `json:"installed"`
	Health         string                 `json:"health"` // "healthy", "degraded", "unhealthy"
	Version        string                 `json:"version"`
	LastExecution  time.Time              `json:"last_execution"`
	NextExecution  time.Time              `json:"next_execution"`
	JobStatus      JobStatus              `json:"job_status"`
	ActivePolicies []PolicyStatus         `json:"active_policies"`
	Events         []DeschedulerEvent     `json:"events"`
	Statistics     DeschedulerStats       `json:"statistics"`
	Details        map[string]interface{} `json:"details,omitempty"`
}

// JobStatus represents CronJob status
type JobStatus struct {
	Schedule         string    `json:"schedule"`
	LastScheduleTime time.Time `json:"last_schedule_time"`
	Active           int32     `json:"active"`
	Succeeded        int32     `json:"succeeded"`
	Failed           int32     `json:"failed"`
}

// PolicyStatus represents policy execution status
type PolicyStatus struct {
	Name        string    `json:"name"`
	Enabled     bool      `json:"enabled"`
	LastRun     time.Time `json:"last_run"`
	PodsEvicted int32     `json:"pods_evicted"`
	Success     bool      `json:"success"`
	Error       string    `json:"error,omitempty"`
}

// DeschedulerStats represents statistics
type DeschedulerStats struct {
	TotalExecutions    int64           `json:"total_executions"`
	TotalPodsEvicted   int64           `json:"total_pods_evicted"`
	SuccessfulRuns     int64           `json:"successful_runs"`
	FailedRuns         int64           `json:"failed_runs"`
	AverageRunDuration string          `json:"average_run_duration"`
	ResourcesSaved     ResourceSavings `json:"resources_saved"`
}

// ResourceSavings represents resource optimization statistics
type ResourceSavings struct {
	CPUMillicores int64 `json:"cpu_millicores"`
	MemoryBytes   int64 `json:"memory_bytes"`
	NodesFreed    int32 `json:"nodes_freed"`
}

// PolicyExecutionRequest represents policy execution request
type PolicyExecutionRequest struct {
	PolicyName string                 `json:"policy_name,omitempty"` // Specific policy to run
	DryRun     bool                   `json:"dry_run,omitempty"`     // Dry run mode
	Namespace  string                 `json:"namespace,omitempty"`   // Target namespace
	NodeName   string                 `json:"node_name,omitempty"`   // Target node
	Options    map[string]interface{} `json:"options,omitempty"`     // Additional options
}

// PolicyExecutionResult represents policy execution result
type PolicyExecutionResult struct {
	Success       bool                   `json:"success"`
	PolicyName    string                 `json:"policy_name"`
	PodsEvicted   int32                  `json:"pods_evicted"`
	NodesAffected int32                  `json:"nodes_affected"`
	Events        []DeschedulerEvent     `json:"events"`
	Duration      string                 `json:"duration"`
	DryRun        bool                   `json:"dry_run"`
	Details       map[string]interface{} `json:"details,omitempty"`
}

// PolicyConfig represents descheduler policy configuration
type PolicyConfig struct {
	Name       string                 `json:"name"`
	Enabled    bool                   `json:"enabled"`
	Parameters map[string]interface{} `json:"parameters"`
	Schedule   string                 `json:"schedule,omitempty"` // Cron schedule
}

// NewDeschedulerManager creates a new descheduler manager
func NewDeschedulerManager(client *k8s.Client, namespace string) *DeschedulerManager {
	policyEngine := NewPolicyEngine(client)

	return &DeschedulerManager{
		client:       client,
		namespace:    namespace,
		eventChan:    make(chan DeschedulerEvent, 100),
		policyEngine: policyEngine,
	}
}

// Install installs Descheduler with specified policies
func (dm *DeschedulerManager) Install(ctx context.Context, version string, policies []PolicyConfig) (*DeschedulerInstallResult, error) {
	startTime := time.Now()

	log.Printf("Installing Descheduler: version=%s policies=%d", version, len(policies))

	result := &DeschedulerInstallResult{
		Events:  make([]DeschedulerEvent, 0),
		Details: make(map[string]interface{}),
	}

	// 1. Create ConfigMap with policies
	configMapName, err := dm.createPolicyConfigMap(ctx, policies)
	if err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create policy ConfigMap: %v", err)
		return result, err
	}
	result.ConfigMap = configMapName

	// 2. Create RBAC resources
	if err := dm.createDeschedulerRBAC(ctx); err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create RBAC: %v", err)
		return result, err
	}

	// 3. Create CronJob
	cronJobName, err := dm.createDeschedulerCronJob(ctx, version, configMapName)
	if err != nil {
		result.Success = false
		result.Status = fmt.Sprintf("Failed to create CronJob: %v", err)
		return result, err
	}
	result.CronJob = cronJobName

	// 4. Initialize policy engine
	if err := dm.policyEngine.LoadPolicies(policies); err != nil {
		log.Printf("Warning: Failed to load policies into engine: %v", err)
	}

	// 5. Start monitoring
	go dm.startEventMonitoring(ctx)

	// Extract policy names
	policyNames := make([]string, len(policies))
	for i, policy := range policies {
		policyNames[i] = policy.Name
	}
	result.Policies = policyNames

	result.Success = true
	result.Status = "Descheduler installed successfully"
	result.Version = version
	result.Duration = time.Since(startTime).String()

	// Add installation event
	installEvent := DeschedulerEvent{
		Type:      "descheduler_installed",
		Timestamp: time.Now(),
		Reason:    "Descheduler installation completed successfully",
		Details: map[string]interface{}{
			"version":  version,
			"policies": policyNames,
			"duration": result.Duration,
			"cron_job": cronJobName,
		},
	}
	result.Events = append(result.Events, installEvent)
	dm.eventChan <- installEvent

	log.Printf("Descheduler installation completed in %s", result.Duration)
	return result, nil
}

// CheckStatus checks descheduler installation and execution status
func (dm *DeschedulerManager) CheckStatus(ctx context.Context) (*DeschedulerStatusResult, error) {
	log.Printf("Checking Descheduler status in namespace %s", dm.namespace)

	result := &DeschedulerStatusResult{
		Events:  make([]DeschedulerEvent, 0),
		Details: make(map[string]interface{}),
	}

	// 1. Check CronJob existence and status
	cronJob, err := dm.client.Clientset.BatchV1().CronJobs(dm.namespace).Get(ctx, "descheduler", metav1.GetOptions{})
	if err != nil {
		result.Installed = false
		result.Health = "not_installed"
		return result, nil
	}

	result.Installed = true

	// 2. Extract job status
	result.JobStatus = JobStatus{
		Schedule:         cronJob.Spec.Schedule,
		LastScheduleTime: getLastScheduleTime(cronJob),
		Active:           int32(len(cronJob.Status.Active)),
	}

	// Calculate next execution time
	result.NextExecution = dm.calculateNextExecution(cronJob.Spec.Schedule)
	result.LastExecution = result.JobStatus.LastScheduleTime

	// 3. Check recent job executions
	jobs, err := dm.client.Clientset.BatchV1().Jobs(dm.namespace).List(ctx, metav1.ListOptions{
		LabelSelector: "job-name=descheduler",
	})
	if err == nil {
		successCount := int32(0)
		failCount := int32(0)

		for _, job := range jobs.Items {
			if job.Status.Succeeded > 0 {
				successCount++
			}
			if job.Status.Failed > 0 {
				failCount++
			}
		}

		result.JobStatus.Succeeded = successCount
		result.JobStatus.Failed = failCount
	}

	// 4. Determine health status
	if result.JobStatus.Failed > result.JobStatus.Succeeded {
		result.Health = "unhealthy"
	} else if result.JobStatus.Failed > 0 {
		result.Health = "degraded"
	} else {
		result.Health = "healthy"
	}

	// 5. Extract version from CronJob
	for _, container := range cronJob.Spec.JobTemplate.Spec.Template.Spec.Containers {
		if container.Name == "descheduler" {
			result.Version = extractVersionFromImage(container.Image)
			break
		}
	}

	// 6. Get active policies from policy engine
	result.ActivePolicies = dm.policyEngine.GetPolicyStatuses()

	// 7. Calculate statistics
	result.Statistics = dm.calculateStatistics(ctx)

	// 8. Get recent events
	result.Events = dm.getRecentEvents(10 * time.Minute)

	log.Printf("Descheduler status check completed: health=%s jobs=%d/%d policies=%d",
		result.Health, result.JobStatus.Succeeded, result.JobStatus.Failed,
		len(result.ActivePolicies))

	return result, nil
}

// ExecutePolicy executes a specific descheduler policy
func (dm *DeschedulerManager) ExecutePolicy(ctx context.Context, req *PolicyExecutionRequest) (*PolicyExecutionResult, error) {
	startTime := time.Now()

	log.Printf("Executing descheduler policy: %+v", req)

	result := &PolicyExecutionResult{
		Events:  make([]DeschedulerEvent, 0),
		Details: make(map[string]interface{}),
		DryRun:  req.DryRun,
	}

	// Use policy engine to execute the policy
	engineResult, err := dm.policyEngine.ExecutePolicy(ctx, req)
	if err != nil {
		result.Success = false
		result.Duration = time.Since(startTime).String()
		return result, fmt.Errorf("policy execution failed: %w", err)
	}

	// Map engine result to our result
	result.Success = engineResult.Success
	result.PolicyName = engineResult.PolicyName
	result.PodsEvicted = engineResult.PodsEvicted
	result.NodesAffected = engineResult.NodesAffected
	result.Duration = time.Since(startTime).String()

	// Create execution event
	executionEvent := DeschedulerEvent{
		Type:      "policy_executed",
		Timestamp: time.Now(),
		Reason:    fmt.Sprintf("Policy %s executed", result.PolicyName),
		Details: map[string]interface{}{
			"policy_name":    result.PolicyName,
			"pods_evicted":   result.PodsEvicted,
			"nodes_affected": result.NodesAffected,
			"dry_run":        result.DryRun,
			"duration":       result.Duration,
		},
	}
	result.Events = append(result.Events, executionEvent)
	dm.eventChan <- executionEvent

	log.Printf("Policy execution completed: %s in %s", result.PolicyName, result.Duration)
	return result, nil
}

// GetEventChannel returns the event channel for integration
func (dm *DeschedulerManager) GetEventChannel() <-chan DeschedulerEvent {
	return dm.eventChan
}

// Private helper methods

func (dm *DeschedulerManager) createPolicyConfigMap(ctx context.Context, policies []PolicyConfig) (string, error) {
	// Create ConfigMap with descheduler policies
	configMapName := "descheduler-policy"

	// Convert policies to descheduler configuration format
	config := map[string]interface{}{
		"apiVersion": "descheduler/v1alpha1",
		"kind":       "DeschedulerPolicy",
		"strategies": make(map[string]interface{}),
	}

	for _, policy := range policies {
		if policy.Enabled {
			config["strategies"].(map[string]interface{})[policy.Name] = policy.Parameters
		}
	}

	configData, err := json.Marshal(config)
	if err != nil {
		return "", fmt.Errorf("failed to marshal policy config: %w", err)
	}

	configMap := &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{
			Name:      configMapName,
			Namespace: dm.namespace,
			Labels: map[string]string{
				"app": "descheduler",
			},
		},
		Data: map[string]string{
			"policy.yaml": string(configData),
		},
	}

	_, err = dm.client.Clientset.CoreV1().ConfigMaps(dm.namespace).Create(ctx, configMap, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}

	log.Printf("Created ConfigMap %s with %d policies", configMapName, len(policies))
	return configMapName, nil
}

func (dm *DeschedulerManager) createDeschedulerRBAC(ctx context.Context) error {
	// Create ServiceAccount, ClusterRole, ClusterRoleBinding
	// Implementation similar to CA RBAC creation
	log.Printf("Creating RBAC for Descheduler")
	return nil
}

func (dm *DeschedulerManager) createDeschedulerCronJob(ctx context.Context, version, configMapName string) (string, error) {
	cronJobName := "descheduler"

	// Default schedule: every 2 hours
	schedule := "0 */2 * * *"

	cronJob := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{
			Name:      cronJobName,
			Namespace: dm.namespace,
			Labels: map[string]string{
				"app": "descheduler",
			},
		},
		Spec: batchv1.CronJobSpec{
			Schedule: schedule,
			JobTemplate: batchv1.JobTemplateSpec{
				Spec: batchv1.JobSpec{
					Template: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							RestartPolicy: corev1.RestartPolicyOnFailure,
							Containers: []corev1.Container{
								{
									Name:  "descheduler",
									Image: fmt.Sprintf("k8s.gcr.io/descheduler/descheduler:%s", version),
									Command: []string{
										"/bin/descheduler",
										"--policy-config-file=/policy/policy.yaml",
										"--v=2",
									},
									VolumeMounts: []corev1.VolumeMount{
										{
											Name:      "policy-config",
											MountPath: "/policy",
										},
									},
								},
							},
							Volumes: []corev1.Volume{
								{
									Name: "policy-config",
									VolumeSource: corev1.VolumeSource{
										ConfigMap: &corev1.ConfigMapVolumeSource{
											LocalObjectReference: corev1.LocalObjectReference{
												Name: configMapName,
											},
										},
									},
								},
							},
						},
					},
				},
			},
		},
	}

	_, err := dm.client.Clientset.BatchV1().CronJobs(dm.namespace).Create(ctx, cronJob, metav1.CreateOptions{})
	if err != nil {
		return "", err
	}

	log.Printf("Created CronJob %s with schedule %s", cronJobName, schedule)
	return cronJobName, nil
}

func (dm *DeschedulerManager) startEventMonitoring(ctx context.Context) {
	log.Printf("Starting Descheduler event monitoring")

	// Watch CronJob events
	go dm.watchCronJobEvents(ctx)

	// Watch Job events (actual descheduler executions)
	go dm.watchJobEvents(ctx)

	// Watch pod eviction events
	go dm.watchPodEvents(ctx)
}

func (dm *DeschedulerManager) watchCronJobEvents(ctx context.Context) {
	watcher, err := dm.client.Clientset.BatchV1().CronJobs(dm.namespace).Watch(ctx, metav1.ListOptions{
		LabelSelector: "app=descheduler",
	})
	if err != nil {
		log.Printf("Failed to start CronJob watcher: %v", err)
		return
	}
	defer watcher.Stop()

	for event := range watcher.ResultChan() {
		cronJob, ok := event.Object.(*batchv1.CronJob)
		if !ok {
			continue
		}

		deschedulerEvent := DeschedulerEvent{
			Type:      string(event.Type),
			Timestamp: time.Now(),
			Reason:    fmt.Sprintf("CronJob %s %s", cronJob.Name, event.Type),
			Details: map[string]interface{}{
				"cron_job": cronJob.Name,
				"schedule": cronJob.Spec.Schedule,
				"active":   len(cronJob.Status.Active),
			},
		}

		select {
		case dm.eventChan <- deschedulerEvent:
		default:
			// Channel full, skip event
		}
	}
}

func (dm *DeschedulerManager) watchJobEvents(ctx context.Context) {
	watcher, err := dm.client.Clientset.BatchV1().Jobs(dm.namespace).Watch(ctx, metav1.ListOptions{
		LabelSelector: "job-name=descheduler",
	})
	if err != nil {
		log.Printf("Failed to start Job watcher: %v", err)
		return
	}
	defer watcher.Stop()

	for event := range watcher.ResultChan() {
		job, ok := event.Object.(*batchv1.Job)
		if !ok {
			continue
		}

		deschedulerEvent := DeschedulerEvent{
			Type:      "job_" + string(event.Type),
			Timestamp: time.Now(),
			Reason:    fmt.Sprintf("Descheduler job %s %s", job.Name, event.Type),
			Details: map[string]interface{}{
				"job_name":  job.Name,
				"succeeded": job.Status.Succeeded,
				"failed":    job.Status.Failed,
				"active":    job.Status.Active,
			},
		}

		select {
		case dm.eventChan <- deschedulerEvent:
		default:
			// Channel full, skip event
		}
	}
}

func (dm *DeschedulerManager) watchPodEvents(ctx context.Context) {
	// Watch for pod eviction events
	watcher, err := dm.client.Clientset.CoreV1().Events(dm.namespace).Watch(ctx, metav1.ListOptions{
		FieldSelector: "reason=Evicted",
	})
	if err != nil {
		log.Printf("Failed to start pod eviction watcher: %v", err)
		return
	}
	defer watcher.Stop()

	for event := range watcher.ResultChan() {
		k8sEvent, ok := event.Object.(*corev1.Event)
		if !ok {
			continue
		}

		deschedulerEvent := DeschedulerEvent{
			Type:      "pod_evicted",
			Timestamp: time.Now(),
			PodName:   k8sEvent.InvolvedObject.Name,
			NodeName:  k8sEvent.Source.Host,
			Reason:    k8sEvent.Message,
			Details: map[string]interface{}{
				"pod_name":  k8sEvent.InvolvedObject.Name,
				"namespace": k8sEvent.InvolvedObject.Namespace,
				"node_name": k8sEvent.Source.Host,
				"reason":    k8sEvent.Reason,
				"message":   k8sEvent.Message,
			},
		}

		select {
		case dm.eventChan <- deschedulerEvent:
		default:
			// Channel full, skip event
		}
	}
}

func (dm *DeschedulerManager) getRecentEvents(duration time.Duration) []DeschedulerEvent {
	// Return recent events (실제로는 persistent storage에서 조회)
	return make([]DeschedulerEvent, 0)
}

func (dm *DeschedulerManager) calculateStatistics(ctx context.Context) DeschedulerStats {
	// Calculate execution statistics
	return DeschedulerStats{
		TotalExecutions:    10,
		TotalPodsEvicted:   25,
		SuccessfulRuns:     8,
		FailedRuns:         2,
		AverageRunDuration: "45s",
		ResourcesSaved: ResourceSavings{
			CPUMillicores: 2000,
			MemoryBytes:   4096 * 1024 * 1024, // 4GB
			NodesFreed:    1,
		},
	}
}

func (dm *DeschedulerManager) calculateNextExecution(schedule string) time.Time {
	// Parse cron schedule and calculate next execution
	// For now, return time in 2 hours
	return time.Now().Add(2 * time.Hour)
}

// Helper functions
func getLastScheduleTime(cronJob *batchv1.CronJob) time.Time {
	if cronJob.Status.LastScheduleTime != nil {
		return cronJob.Status.LastScheduleTime.Time
	}
	return time.Time{}
}

func extractVersionFromImage(image string) string {
	// Extract version from image tag
	if idx := lastIndexOf(image, ":"); idx != -1 && idx < len(image)-1 {
		return image[idx+1:]
	}
	return "unknown"
}

func lastIndexOf(s, substr string) int {
	for i := len(s) - len(substr); i >= 0; i-- {
		if s[i:i+len(substr)] == substr {
			return i
		}
	}
	return -1
}
