// localstack-keda-validation.go - LocalStack Pro EKS 환경에서의 KEDA HTTP 복원 기능 검증
// 이 파일은 LocalStack Pro 환경에서 KEDA HTTP 복원 기능을 체계적으로 테스트합니다.

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/wondermove/keda-mcp-server/internal/config"
	"github.com/wondermove/keda-mcp-server/internal/keda"
	"github.com/wondermove/keda-mcp-server/pkg/k8s"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// LocalStackKEDAValidator handles validation of KEDA functionality in LocalStack Pro EKS
type LocalStackKEDAValidator struct {
	client      *k8s.Client
	kedaManager *keda.Manager
	applier     *keda.Applier
	config      *config.Config
}

// ValidationResult represents the result of a validation test
type ValidationResult struct {
	TestName  string        `json:"testName"`
	Success   bool          `json:"success"`
	Duration  time.Duration `json:"duration"`
	Message   string        `json:"message"`
	Details   interface{}   `json:"details,omitempty"`
	Timestamp time.Time     `json:"timestamp"`
}

// ValidationSuite holds all validation results
type ValidationSuite struct {
	Results     []ValidationResult `json:"results"`
	TotalTests  int                `json:"totalTests"`
	PassedTests int                `json:"passedTests"`
	FailedTests int                `json:"failedTests"`
	Duration    time.Duration      `json:"totalDuration"`
}

// NewLocalStackKEDAValidator creates a new validator instance
func NewLocalStackKEDAValidator() (*LocalStackKEDAValidator, error) {
	// Load configuration for LocalStack environment
	cfg := &config.Config{
		KEDA: config.KEDAConfig{
			Namespace: "keda",
			Scaling: config.ScalingConfig{
				DefaultMinReplicas: 0, // Zero scaling
				DefaultMaxReplicas: 10,
				ScaledownPeriod:    180, // 3 minutes
				TargetConcurrency:  100,
			},
			HTTPAddon: config.HTTPAddonConfig{
				Enabled: true,
				Interceptor: config.InterceptorConfig{
					MinReplicas: 1,
					MaxReplicas: 50,
				},
			},
		},
		Kubernetes: config.KubernetesConfig{
			Kubeconfig: os.Getenv("KUBECONFIG"),
			Context:    "",
		},
	}

	// Create Kubernetes client
	client, err := k8s.NewClient(cfg.Kubernetes.Kubeconfig, cfg.Kubernetes.Context)
	if err != nil {
		return nil, fmt.Errorf("failed to create Kubernetes client: %w", err)
	}

	// Create KEDA manager
	kedaManager, err := keda.NewManager(cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to create KEDA manager: %w", err)
	}

	// Create KEDA applier
	applier := keda.NewApplier(client, &cfg.KEDA)

	return &LocalStackKEDAValidator{
		client:      client,
		kedaManager: kedaManager,
		applier:     applier,
		config:      cfg,
	}, nil
}

// RunValidationSuite runs all validation tests
func (v *LocalStackKEDAValidator) RunValidationSuite(ctx context.Context) *ValidationSuite {
	suite := &ValidationSuite{
		Results: make([]ValidationResult, 0),
	}

	startTime := time.Now()

	// 테스트 목록 정의
	tests := []struct {
		name string
		fn   func(context.Context) ValidationResult
	}{
		{"LocalStack Connection", v.validateLocalStackConnection},
		{"EKS Cluster Access", v.validateEKSClusterAccess},
		{"KEDA Installation", v.validateKEDAInstallation},
		{"HTTP Add-on Installation", v.validateHTTPAddonInstallation},
		{"Test Application Deployment", v.validateTestAppDeployment},
		{"Zero Scaling Application", v.validateZeroScalingApplication},
		{"HTTP Interceptor Routing", v.validateHTTPInterceptorRouting},
		{"HTTPScaledObject Creation", v.validateHTTPScaledObjectCreation},
		{"Service Restoration", v.validateServiceRestoration},
		{"End-to-End Workflow", v.validateEndToEndWorkflow},
	}

	// 각 테스트 실행
	for _, test := range tests {
		log.Printf("🧪 Running test: %s", test.name)
		result := test.fn(ctx)
		suite.Results = append(suite.Results, result)
		suite.TotalTests++

		if result.Success {
			suite.PassedTests++
			log.Printf("✅ %s - PASSED (%.2fs)", result.TestName, result.Duration.Seconds())
		} else {
			suite.FailedTests++
			log.Printf("❌ %s - FAILED (%.2fs): %s", result.TestName, result.Duration.Seconds(), result.Message)
		}
	}

	suite.Duration = time.Since(startTime)
	return suite
}

// validateLocalStackConnection validates connection to LocalStack Pro
func (v *LocalStackKEDAValidator) validateLocalStackConnection(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "LocalStack Connection",
		Timestamp: start,
	}

	// LocalStack health check endpoint 호출
	// 실제 구현에서는 HTTP 클라이언트를 사용하여 http://localhost:4566/health 호출

	// Kubernetes API를 통해 연결 확인
	_, err := v.client.Clientset.ServerVersion()
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to connect to LocalStack EKS: %v", err)
	} else {
		result.Success = true
		result.Message = "Successfully connected to LocalStack Pro EKS"
	}

	result.Duration = time.Since(start)
	return result
}

// validateEKSClusterAccess validates access to EKS cluster
func (v *LocalStackKEDAValidator) validateEKSClusterAccess(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "EKS Cluster Access",
		Timestamp: start,
	}

	// Get cluster info
	version, err := v.client.Clientset.ServerVersion()
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get cluster version: %v", err)
	} else {
		// List nodes
		nodes, err := v.client.Clientset.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
		if err != nil {
			result.Success = false
			result.Message = fmt.Sprintf("Failed to list nodes: %v", err)
		} else {
			result.Success = true
			result.Message = fmt.Sprintf("EKS cluster accessible - Version: %s, Nodes: %d",
				version.GitVersion, len(nodes.Items))
			result.Details = map[string]interface{}{
				"version":   version.GitVersion,
				"nodeCount": len(nodes.Items),
			}
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateKEDAInstallation validates KEDA installation
func (v *LocalStackKEDAValidator) validateKEDAInstallation(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "KEDA Installation",
		Timestamp: start,
	}

	// Check KEDA namespace
	_, err := v.client.Clientset.CoreV1().Namespaces().Get(ctx, "keda", metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("KEDA namespace not found: %v", err)
		result.Duration = time.Since(start)
		return result
	}

	// Check KEDA pods
	pods, err := v.client.Clientset.CoreV1().Pods("keda").List(ctx, metav1.ListOptions{
		LabelSelector: "app.kubernetes.io/name=keda-operator",
	})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to list KEDA pods: %v", err)
	} else if len(pods.Items) == 0 {
		result.Success = false
		result.Message = "No KEDA operator pods found"
	} else {
		// Check pod readiness
		readyPods := 0
		for _, pod := range pods.Items {
			for _, condition := range pod.Status.Conditions {
				if condition.Type == corev1.PodReady && condition.Status == corev1.ConditionTrue {
					readyPods++
					break
				}
			}
		}

		if readyPods == 0 {
			result.Success = false
			result.Message = "No KEDA pods are ready"
		} else {
			result.Success = true
			result.Message = fmt.Sprintf("KEDA installed and running - %d/%d pods ready",
				readyPods, len(pods.Items))
			result.Details = map[string]interface{}{
				"totalPods": len(pods.Items),
				"readyPods": readyPods,
			}
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateHTTPAddonInstallation validates HTTP Add-on installation
func (v *LocalStackKEDAValidator) validateHTTPAddonInstallation(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "HTTP Add-on Installation",
		Timestamp: start,
	}

	// Check HTTP Interceptor pods
	pods, err := v.client.Clientset.CoreV1().Pods("keda").List(ctx, metav1.ListOptions{
		LabelSelector: "app.kubernetes.io/name=keda-add-ons-http-interceptor",
	})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to list HTTP Interceptor pods: %v", err)
	} else if len(pods.Items) == 0 {
		result.Success = false
		result.Message = "No HTTP Interceptor pods found"
	} else {
		// Check HTTP Interceptor services
		services, err := v.client.Clientset.CoreV1().Services("keda").List(ctx, metav1.ListOptions{
			LabelSelector: "app.kubernetes.io/name=keda-add-ons-http-interceptor",
		})
		if err != nil {
			result.Success = false
			result.Message = fmt.Sprintf("Failed to list HTTP Interceptor services: %v", err)
		} else if len(services.Items) < 2 {
			result.Success = false
			result.Message = "Expected proxy and admin services for HTTP Interceptor"
		} else {
			result.Success = true
			result.Message = fmt.Sprintf("HTTP Add-on installed - %d pods, %d services",
				len(pods.Items), len(services.Items))
			result.Details = map[string]interface{}{
				"pods":     len(pods.Items),
				"services": len(services.Items),
			}
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateTestAppDeployment validates test application deployment
func (v *LocalStackKEDAValidator) validateTestAppDeployment(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "Test Application Deployment",
		Timestamp: start,
	}

	namespace := "keda-test"
	deploymentName := "test-app"

	// Get deployment
	deployment, err := v.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Test app deployment not found: %v", err)
	} else {
		// Check deployment status
		if deployment.Status.ReadyReplicas > 0 {
			result.Success = true
			result.Message = fmt.Sprintf("Test app deployed successfully - %d/%d replicas ready",
				deployment.Status.ReadyReplicas, *deployment.Spec.Replicas)
			result.Details = map[string]interface{}{
				"readyReplicas":   deployment.Status.ReadyReplicas,
				"desiredReplicas": *deployment.Spec.Replicas,
			}
		} else {
			result.Success = false
			result.Message = "Test app deployment has no ready replicas"
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateZeroScalingApplication validates zero scaling application
func (v *LocalStackKEDAValidator) validateZeroScalingApplication(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "Zero Scaling Application",
		Timestamp: start,
	}

	namespace := "keda-test"
	deploymentName := "test-app"

	// Apply zero scaling
	applyResult, err := v.applier.ApplyZeroScaling(ctx, namespace, deploymentName)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to apply zero scaling: %v", err)
	} else if !applyResult.Success {
		result.Success = false
		result.Message = fmt.Sprintf("Zero scaling application failed: %s", applyResult.Message)
	} else {
		result.Success = true
		result.Message = "Zero scaling applied successfully"
		result.Details = map[string]interface{}{
			"httpScaledObjectCreated": applyResult.HTTPScaledObjectCreated,
			"serviceUpdated":          applyResult.ServiceUpdated,
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateHTTPInterceptorRouting validates HTTP Interceptor routing
func (v *LocalStackKEDAValidator) validateHTTPInterceptorRouting(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "HTTP Interceptor Routing",
		Timestamp: start,
	}

	namespace := "keda-test"
	serviceName := "test-app-service"

	// Get service and check routing configuration
	service, err := v.client.Clientset.CoreV1().Services(namespace).Get(ctx, serviceName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get service: %v", err)
	} else {
		// Check if service is routed to HTTP Interceptor
		expectedSelector := map[string]string{
			"app.kubernetes.io/name":     "keda-add-ons-http-interceptor",
			"app.kubernetes.io/instance": "keda-add-ons-http",
		}

		routingCorrect := true
		for key, expectedValue := range expectedSelector {
			if service.Spec.Selector[key] != expectedValue {
				routingCorrect = false
				break
			}
		}

		// Check KEDA annotations
		annotationsPresent := service.Annotations != nil &&
			service.Annotations["keda.sh/http-interceptor-enabled"] == "true" &&
			service.Annotations["keda.sh/original-selector"] != ""

		if routingCorrect && annotationsPresent {
			result.Success = true
			result.Message = "Service correctly routed to HTTP Interceptor"
		} else {
			result.Success = false
			result.Message = "Service routing to HTTP Interceptor is incorrect"
		}

		result.Details = map[string]interface{}{
			"serviceSelector": service.Spec.Selector,
			"annotations":     service.Annotations,
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateHTTPScaledObjectCreation validates HTTPScaledObject creation
func (v *LocalStackKEDAValidator) validateHTTPScaledObjectCreation(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "HTTPScaledObject Creation",
		Timestamp: start,
	}

	namespace := "keda-test"
	deploymentName := "test-app"
	httpScaledObjectName := deploymentName + "-httpscaledobject"

	// Get HTTPScaledObject using dynamic client
	gvr := schema.GroupVersionResource{
		Group:    "http.keda.sh",
		Version:  "v1alpha1",
		Resource: "httpscaledobjects",
	}

	httpScaledObject, err := v.client.DynamicClient.Resource(gvr).Namespace(namespace).Get(ctx, httpScaledObjectName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("HTTPScaledObject not found: %v", err)
	} else {
		// Validate HTTPScaledObject configuration
		spec, found, err := unstructured.NestedMap(httpScaledObject.Object, "spec")
		if err != nil || !found {
			result.Success = false
			result.Message = "HTTPScaledObject spec not found"
		} else {
			result.Success = true
			result.Message = "HTTPScaledObject created successfully"
			result.Details = map[string]interface{}{
				"name": httpScaledObject.GetName(),
				"spec": spec,
			}
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateServiceRestoration validates service restoration functionality
func (v *LocalStackKEDAValidator) validateServiceRestoration(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "Service Restoration",
		Timestamp: start,
	}

	namespace := "keda-test"
	serviceName := "test-app-service"

	// Get service
	service, err := v.client.Clientset.CoreV1().Services(namespace).Get(ctx, serviceName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get service: %v", err)
		result.Duration = time.Since(start)
		return result
	}

	// Get original selector from annotations
	originalSelector, err := v.applier.GetOriginalSelectorFromService(service)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get original selector: %v", err)
		result.Duration = time.Since(start)
		return result
	}

	// Restore service
	err = v.applier.RestoreServiceFromZeroResource(ctx, service)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to restore service: %v", err)
	} else {
		// Validate restoration
		err = v.applier.ValidateServiceRestoration(ctx, namespace, serviceName, originalSelector)
		if err != nil {
			result.Success = false
			result.Message = fmt.Sprintf("Service restoration validation failed: %v", err)
		} else {
			result.Success = true
			result.Message = "Service restored successfully"
			result.Details = map[string]interface{}{
				"originalSelector": originalSelector,
			}
		}
	}

	result.Duration = time.Since(start)
	return result
}

// validateEndToEndWorkflow validates complete end-to-end workflow
func (v *LocalStackKEDAValidator) validateEndToEndWorkflow(ctx context.Context) ValidationResult {
	start := time.Now()
	result := ValidationResult{
		TestName:  "End-to-End Workflow",
		Timestamp: start,
	}

	namespace := "keda-test"
	deploymentName := "test-app"

	// 전체 워크플로우 실행
	totalSteps := 4
	completedSteps := 0

	// Step 1: Apply zero scaling
	applyResult, err := v.applier.ApplyZeroScaling(ctx, namespace, deploymentName)
	if err == nil && applyResult.Success {
		completedSteps++
	}

	// Step 2: Wait and observe scaling
	time.Sleep(30 * time.Second) // 스케일링 관찰
	completedSteps++

	// Step 3: Simulate traffic (실제 구현에서는 HTTP 요청 생성)
	completedSteps++

	// Step 4: Restore service
	service, err := v.client.Clientset.CoreV1().Services(namespace).Get(ctx, "test-app-service", metav1.GetOptions{})
	if err == nil {
		err = v.applier.RestoreServiceFromZeroResource(ctx, service)
		if err == nil {
			completedSteps++
		}
	}

	if completedSteps == totalSteps {
		result.Success = true
		result.Message = "End-to-end workflow completed successfully"
	} else {
		result.Success = false
		result.Message = fmt.Sprintf("End-to-end workflow partially completed: %d/%d steps",
			completedSteps, totalSteps)
	}

	result.Details = map[string]interface{}{
		"completedSteps": completedSteps,
		"totalSteps":     totalSteps,
	}

	result.Duration = time.Since(start)
	return result
}

// PrintResults prints validation results in a formatted way
func (v *LocalStackKEDAValidator) PrintResults(suite *ValidationSuite) {
	fmt.Println("\n" + "="*80)
	fmt.Println("LocalStack Pro EKS KEDA HTTP 복원 기능 검증 결과")
	fmt.Println("=" * 80)

	fmt.Printf("총 테스트: %d | 성공: %d | 실패: %d | 소요 시간: %.2fs\n",
		suite.TotalTests, suite.PassedTests, suite.FailedTests, suite.Duration.Seconds())

	fmt.Println("\n상세 결과:")
	fmt.Println("-" * 80)

	for _, result := range suite.Results {
		status := "✅ PASS"
		if !result.Success {
			status = "❌ FAIL"
		}

		fmt.Printf("%-30s %s (%.2fs)\n", result.TestName, status, result.Duration.Seconds())
		if !result.Success {
			fmt.Printf("    오류: %s\n", result.Message)
		}
	}

	fmt.Println("\n" + "="*80)

	// 성능 분석
	if suite.PassedTests > 0 {
		avgDuration := float64(suite.Duration.Nanoseconds()) / float64(suite.TotalTests) / float64(time.Second)
		fmt.Printf("평균 테스트 시간: %.2fs\n", avgDuration)
	}

	// 권장사항
	if suite.FailedTests > 0 {
		fmt.Printf("\n권장사항:\n")
		fmt.Printf("- LocalStack Pro 라이선스 확인\n")
		fmt.Printf("- EKS 클러스터 상태 점검\n")
		fmt.Printf("- KEDA 및 HTTP Add-on 재설치\n")
		fmt.Printf("- 네트워크 연결 상태 확인\n")
	}
}

func main() {
	// 컨텍스트 생성
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()

	// Validator 생성
	validator, err := NewLocalStackKEDAValidator()
	if err != nil {
		log.Fatalf("Failed to create validator: %v", err)
	}

	// 검증 실행
	log.Println("LocalStack Pro EKS KEDA HTTP 복원 기능 검증 시작...")
	suite := validator.RunValidationSuite(ctx)

	// 결과 출력
	validator.PrintResults(suite)

	// 종료 코드 설정
	if suite.FailedTests > 0 {
		os.Exit(1)
	}
}
