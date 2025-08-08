// internal/webhook/types.go - Admission webhook type definitions

package webhook

import (
	"log"
	"net/http"
	"time"

	admissionv1 "k8s.io/api/admission/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes"

	"github.com/wondermove/keda-mcp-server/internal/config"
)

// WebhookServer holds the webhook server configuration and dependencies
type WebhookServer struct {
	Server    *http.Server
	Config    *config.WebhookConfig
	Logger    *log.Logger
	Clientset kubernetes.Interface

	// Prometheus metrics integration - Complete monitoring solution
	Metrics   *PrometheusMetrics
	startTime time.Time
}

// AdmissionResponse represents the response to an admission request
type AdmissionResponse struct {
	UID       types.UID              `json:"uid"`
	Allowed   bool                   `json:"allowed"`
	Message   string                 `json:"message,omitempty"`
	Patch     []byte                 `json:"patch,omitempty"`
	PatchType *admissionv1.PatchType `json:"patchType,omitempty"`
}

// PodPatch represents a JSON patch operation for Pod modification
type PodPatch struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}

// GracefulTerminationInjector handles the injection of graceful termination settings
type GracefulTerminationInjector struct {
	Config *config.GracefulConfig
	Logger *log.Logger
}

// WebhookMetrics holds metrics for webhook operations
type WebhookMetrics struct {
	RequestsTotal   int64
	RequestsAllowed int64
	RequestsDenied  int64
	MutationsTotal  int64
	ErrorsTotal     int64
	ResponseTimeMs  float64
}

// ContainerIntelligence provides intelligent container type detection and management
type ContainerIntelligence struct {
	detector *containerDetector
}

// NewContainerIntelligence creates a new container intelligence instance
func NewContainerIntelligence() *ContainerIntelligence {
	return &ContainerIntelligence{
		detector: newContainerDetector(),
	}
}

// DetectServerType analyzes container image and returns detected server type
func (ci *ContainerIntelligence) DetectServerType(image string) ServerType {
	return ci.detector.detectServerType(image)
}

// IsWebServer checks if the detected server type is a web server
func (ci *ContainerIntelligence) IsWebServer(serverType ServerType) bool {
	return ci.detector.isWebServer(serverType)
}

// GenerateGracefulShutdownCommands returns server-specific graceful shutdown commands
func (ci *ContainerIntelligence) GenerateGracefulShutdownCommands(serverType ServerType) []string {
	return ci.detector.generateGracefulShutdownCommands(serverType)
}

// GetDetectionRules returns the current detection rules for validation
func (ci *ContainerIntelligence) GetDetectionRules() []ServerDetectionRule {
	return ci.detector.rules
}

// ValidateDetectionAccuracy performs accuracy validation on a set of test images
func (ci *ContainerIntelligence) ValidateDetectionAccuracy(testCases []TestCase) AccuracyMetrics {
	totalTests := len(testCases)
	successCount := 0

	serverTypeStats := make(map[string]*ServerTypeMetrics)

	for _, testCase := range testCases {
		detected := ci.DetectServerType(testCase.Image)
		expected := testCase.ExpectedType

		// Initialize server type stats if needed
		expectedStr := expected.String()
		detectedStr := detected.String()

		if _, exists := serverTypeStats[expectedStr]; !exists {
			serverTypeStats[expectedStr] = &ServerTypeMetrics{}
		}
		if _, exists := serverTypeStats[detectedStr]; !exists {
			serverTypeStats[detectedStr] = &ServerTypeMetrics{}
		}

		serverTypeStats[expectedStr].ExpectedCount++
		serverTypeStats[detectedStr].DetectedCount++

		if detected == expected {
			successCount++
			serverTypeStats[expectedStr].CorrectCount++
		}
	}

	// Calculate metrics
	accuracyRate := float64(successCount) / float64(totalTests)
	falsePositiveRate := 0.0
	falseNegativeRate := 1.0 - accuracyRate

	// Calculate per-server-type metrics
	for _, stats := range serverTypeStats {
		if stats.DetectedCount > 0 {
			stats.Precision = float64(stats.CorrectCount) / float64(stats.DetectedCount)
		}
		if stats.ExpectedCount > 0 {
			stats.Recall = float64(stats.CorrectCount) / float64(stats.ExpectedCount)
		}
		if stats.Precision+stats.Recall > 0 {
			stats.F1Score = 2 * (stats.Precision * stats.Recall) / (stats.Precision + stats.Recall)
		}
	}

	return AccuracyMetrics{
		TotalTests:        totalTests,
		SuccessCount:      successCount,
		AccuracyRate:      accuracyRate,
		FalsePositiveRate: falsePositiveRate,
		FalseNegativeRate: falseNegativeRate,
		ByServerType:      serverTypeStats,
	}
}

// TestCase represents a test case for container intelligence validation
type TestCase struct {
	Image        string     `json:"image"`
	ExpectedType ServerType `json:"expected_type"`
	Description  string     `json:"description"`
}

// AccuracyMetrics holds accuracy measurement results
type AccuracyMetrics struct {
	TotalTests        int                           `json:"total_tests"`
	SuccessCount      int                           `json:"success_count"`
	AccuracyRate      float64                       `json:"accuracy_rate"`
	FalsePositiveRate float64                       `json:"false_positive_rate"`
	FalseNegativeRate float64                       `json:"false_negative_rate"`
	ByServerType      map[string]*ServerTypeMetrics `json:"by_server_type"`
}

// ServerTypeMetrics holds per-server-type accuracy metrics
type ServerTypeMetrics struct {
	ExpectedCount int     `json:"expected_count"`
	DetectedCount int     `json:"detected_count"`
	CorrectCount  int     `json:"correct_count"`
	Precision     float64 `json:"precision"`
	Recall        float64 `json:"recall"`
	F1Score       float64 `json:"f1_score"`
}

// Constants for webhook operations
const (
	// Annotation keys
	GracefulTerminationAnnotation = "skuber-plus.io/graceful-termination"
	KEDAManagedAnnotation         = "keda.sh/http-scaling-enabled"

	// Webhook endpoints
	MutateEndpoint  = "/mutate"
	HealthEndpoint  = "/healthz"
	MetricsEndpoint = "/metrics"

	// HTTP headers
	ContentTypeJSON = "application/json"

	// Default values
	DefaultTerminationGracePeriodSeconds = 60
	DefaultPreStopDelaySeconds           = 30

	// Error messages
	ErrInvalidAdmissionReview = "invalid admission review request"
	ErrPodPatchFailed         = "failed to create pod patch"
	ErrTLSCertNotFound        = "TLS certificate not found"
)
