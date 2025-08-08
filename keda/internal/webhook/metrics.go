// internal/webhook/metrics.go - Prometheus Metrics Integration for Container Intelligence

package webhook

import (
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// PrometheusMetrics holds all Prometheus metrics for the webhook
type PrometheusMetrics struct {
	// Webhook Request Metrics
	RequestsTotal   *prometheus.CounterVec
	RequestDuration *prometheus.HistogramVec
	MutationsTotal  *prometheus.CounterVec
	ErrorsTotal     *prometheus.CounterVec

	// Container Intelligence Metrics
	DetectionAccuracy  prometheus.Gauge
	ServerTypeDetected *prometheus.CounterVec
	DetectionDuration  *prometheus.HistogramVec
	ModelConfidence    *prometheus.HistogramVec

	// Performance Metrics
	WebhookUptime      prometheus.Gauge
	ConcurrentRequests prometheus.Gauge
	QueueDepth         prometheus.Gauge
	ResponseSize       *prometheus.HistogramVec

	// Security Metrics
	TLSCertExpiry      prometheus.Gauge
	SecurityViolations *prometheus.CounterVec
	AuthFailures       *prometheus.CounterVec

	// Cost Optimization Metrics (skuber-plus integration)
	CostSavingsEstimate prometheus.Gauge
	ResourceOptimized   *prometheus.CounterVec
	EfficiencyRatio     prometheus.Gauge

	// Internal state
	startTime      time.Time
	activeRequests int64  // Use atomic operations for thread-safe access
	mutex          sync.RWMutex
}

// NewPrometheusMetrics creates and registers all Prometheus metrics
func NewPrometheusMetrics() *PrometheusMetrics {
	pm := &PrometheusMetrics{
		startTime: time.Now(),

		// Webhook Request Metrics
		RequestsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "admission_requests_total",
				Help:      "Total number of admission webhook requests processed",
			},
			[]string{"status", "operation", "resource_type", "namespace"},
		),

		RequestDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "admission_duration_seconds",
				Help:      "Duration of webhook admission requests in seconds",
				Buckets:   []float64{.001, .005, .01, .025, .05, .1, .25, .5, 1, 2.5, 5, 10},
			},
			[]string{"status", "operation", "resource_type"},
		),

		MutationsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "mutations_applied_total",
				Help:      "Total number of mutations applied by webhook",
			},
			[]string{"mutation_type", "server_type", "namespace"},
		),

		ErrorsTotal: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "errors_total",
				Help:      "Total number of webhook errors by type",
			},
			[]string{"error_type", "operation"},
		),

		// Container Intelligence Metrics
		DetectionAccuracy: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "keda",
				Subsystem: "container_intelligence",
				Name:      "detection_accuracy_percent",
				Help:      "Current server type detection accuracy percentage",
			},
		),

		ServerTypeDetected: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "container_intelligence",
				Name:      "server_types_detected_total",
				Help:      "Total count of detected server types",
			},
			[]string{"server_type", "image_registry", "accuracy"},
		),

		DetectionDuration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "keda",
				Subsystem: "container_intelligence",
				Name:      "detection_duration_seconds",
				Help:      "Duration of server type detection in seconds",
				Buckets:   []float64{.0001, .0005, .001, .005, .01, .025, .05, .1},
			},
			[]string{"server_type", "detection_method"},
		),

		ModelConfidence: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "keda",
				Subsystem: "container_intelligence",
				Name:      "model_confidence_score",
				Help:      "Confidence score of container type detection",
				Buckets:   []float64{0.1, 0.2, 0.3, 0.4, 0.5, 0.6, 0.7, 0.8, 0.9, 0.95, 0.99, 1.0},
			},
			[]string{"server_type", "pattern_matched"},
		),

		// Performance Metrics
		WebhookUptime: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "uptime_seconds_total",
				Help:      "Total uptime of webhook server in seconds",
			},
		),

		ConcurrentRequests: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "concurrent_requests",
				Help:      "Number of requests currently being processed",
			},
		),

		QueueDepth: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "request_queue_depth",
				Help:      "Number of requests waiting to be processed",
			},
		),

		ResponseSize: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "response_size_bytes",
				Help:      "Size of webhook responses in bytes",
				Buckets:   []float64{100, 500, 1000, 2500, 5000, 10000, 25000, 50000},
			},
			[]string{"status", "has_patches"},
		),

		// Security Metrics
		TLSCertExpiry: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "tls_cert_expiry_seconds",
				Help:      "Time until TLS certificate expires in seconds",
			},
		),

		SecurityViolations: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "security_violations_total",
				Help:      "Total number of security policy violations detected",
			},
			[]string{"violation_type", "severity", "source_ip"},
		),

		AuthFailures: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "keda",
				Subsystem: "webhook",
				Name:      "auth_failures_total",
				Help:      "Total number of authentication failures",
			},
			[]string{"reason", "client_cert_cn"},
		),

		// Cost Optimization Metrics (skuber-plus integration)
		CostSavingsEstimate: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "skuber_plus",
				Subsystem: "keda",
				Name:      "cost_savings_dollars_hourly",
				Help:      "Estimated hourly cost savings from KEDA optimizations in USD",
			},
		),

		ResourceOptimized: prometheus.NewCounterVec(
			prometheus.CounterOpts{
				Namespace: "skuber_plus",
				Subsystem: "keda",
				Name:      "resources_optimized_total",
				Help:      "Total number of resources optimized by Container Intelligence",
			},
			[]string{"resource_type", "optimization_type", "cluster"},
		),

		EfficiencyRatio: prometheus.NewGauge(
			prometheus.GaugeOpts{
				Namespace: "skuber_plus",
				Subsystem: "keda",
				Name:      "efficiency_ratio_percent",
				Help:      "Overall efficiency ratio of Container Intelligence mutations",
			},
		),
	}

	// Register all metrics
	pm.registerMetrics()

	return pm
}

// registerMetrics registers all metrics with Prometheus
func (pm *PrometheusMetrics) registerMetrics() {
	prometheus.MustRegister(
		// Webhook metrics
		pm.RequestsTotal,
		pm.RequestDuration,
		pm.MutationsTotal,
		pm.ErrorsTotal,

		// Container Intelligence metrics
		pm.DetectionAccuracy,
		pm.ServerTypeDetected,
		pm.DetectionDuration,
		pm.ModelConfidence,

		// Performance metrics
		pm.WebhookUptime,
		pm.ConcurrentRequests,
		pm.QueueDepth,
		pm.ResponseSize,

		// Security metrics
		pm.TLSCertExpiry,
		pm.SecurityViolations,
		pm.AuthFailures,

		// Cost optimization metrics
		pm.CostSavingsEstimate,
		pm.ResourceOptimized,
		pm.EfficiencyRatio,
	)
}

// RecordWebhookRequest records metrics for a webhook request
func (pm *PrometheusMetrics) RecordWebhookRequest(operation, resourceType, namespace, status string, duration time.Duration, responseSize int) {
	pm.RequestsTotal.WithLabelValues(status, operation, resourceType, namespace).Inc()
	pm.RequestDuration.WithLabelValues(status, operation, resourceType).Observe(duration.Seconds())

	hasPatch := "false"
	if responseSize > 0 {
		hasPatch = "true"
	}
	pm.ResponseSize.WithLabelValues(status, hasPatch).Observe(float64(responseSize))
}

// RecordMutation records a successful mutation application
func (pm *PrometheusMetrics) RecordMutation(mutationType, serverType, namespace string) {
	pm.MutationsTotal.WithLabelValues(mutationType, serverType, namespace).Inc()
	pm.ResourceOptimized.WithLabelValues("pod", mutationType, "local").Inc()
}

// RecordError records an error occurrence
func (pm *PrometheusMetrics) RecordError(errorType, operation string) {
	pm.ErrorsTotal.WithLabelValues(errorType, operation).Inc()
}

// RecordServerTypeDetection records Container Intelligence detection metrics
func (pm *PrometheusMetrics) RecordServerTypeDetection(serverType, imageRegistry string, confidence float64, duration time.Duration, accurate bool) {
	accuracy := "unknown"
	if accurate {
		accuracy = "correct"
	} else {
		accuracy = "incorrect"
	}

	pm.ServerTypeDetected.WithLabelValues(serverType, imageRegistry, accuracy).Inc()
	pm.DetectionDuration.WithLabelValues(serverType, "pattern_matching").Observe(duration.Seconds())
	pm.ModelConfidence.WithLabelValues(serverType, "pattern_based").Observe(confidence)
}

// UpdateDetectionAccuracy updates the current detection accuracy
func (pm *PrometheusMetrics) UpdateDetectionAccuracy(accuracy float64) {
	pm.DetectionAccuracy.Set(accuracy)
}

// RecordSecurityViolation records a security violation
func (pm *PrometheusMetrics) RecordSecurityViolation(violationType, severity, sourceIP string) {
	pm.SecurityViolations.WithLabelValues(violationType, severity, sourceIP).Inc()
}

// UpdateTLSCertExpiry updates TLS certificate expiry time
func (pm *PrometheusMetrics) UpdateTLSCertExpiry(expiryTime time.Time) {
	pm.TLSCertExpiry.Set(time.Until(expiryTime).Seconds())
}

// UpdateCostSavings updates cost savings estimates
func (pm *PrometheusMetrics) UpdateCostSavings(savingsPerHour float64) {
	pm.CostSavingsEstimate.Set(savingsPerHour)
}

// UpdateEfficiencyRatio updates the overall efficiency ratio
func (pm *PrometheusMetrics) UpdateEfficiencyRatio(ratio float64) {
	pm.EfficiencyRatio.Set(ratio)
}

// IncrementActiveRequests increments active request counter using atomic operations
func (pm *PrometheusMetrics) IncrementActiveRequests() {
	newValue := atomic.AddInt64(&pm.activeRequests, 1)
	pm.ConcurrentRequests.Set(float64(newValue))
}

// DecrementActiveRequests decrements active request counter using atomic operations
func (pm *PrometheusMetrics) DecrementActiveRequests() {
	newValue := atomic.AddInt64(&pm.activeRequests, -1)
	if newValue < 0 {
		// Reset to 0 if somehow went negative
		atomic.StoreInt64(&pm.activeRequests, 0)
		newValue = 0
	}
	pm.ConcurrentRequests.Set(float64(newValue))
}

// UpdateUptime updates webhook uptime metric
func (pm *PrometheusMetrics) UpdateUptime() {
	pm.WebhookUptime.Set(time.Since(pm.startTime).Seconds())
}

// GetMetricsHandler returns HTTP handler for Prometheus metrics
func (pm *PrometheusMetrics) GetMetricsHandler() http.Handler {
	// Update uptime before serving metrics
	pm.UpdateUptime()
	return promhttp.Handler()
}

// ContainerIntelligenceMetrics holds specific metrics for intelligence accuracy tracking
type ContainerIntelligenceMetrics struct {
	testCases    int
	correctCases int
	lastAccuracy float64
	lastUpdate   time.Time
	mutex        sync.RWMutex
}

// NewContainerIntelligenceMetrics creates a new intelligence metrics tracker
func NewContainerIntelligenceMetrics() *ContainerIntelligenceMetrics {
	return &ContainerIntelligenceMetrics{
		lastUpdate: time.Now(),
	}
}

// UpdateAccuracyFromTestResults updates accuracy based on test results
func (cim *ContainerIntelligenceMetrics) UpdateAccuracyFromTestResults(testResults AccuracyMetrics, prometheusMetrics *PrometheusMetrics) {
	cim.mutex.Lock()
	defer cim.mutex.Unlock()

	cim.testCases = testResults.TotalTests
	cim.correctCases = testResults.SuccessCount
	cim.lastAccuracy = testResults.AccuracyRate * 100 // Convert to percentage
	cim.lastUpdate = time.Now()

	// Update Prometheus metrics
	prometheusMetrics.UpdateDetectionAccuracy(cim.lastAccuracy)

	// Record per-server-type accuracy
	for serverType, metrics := range testResults.ByServerType {
		// Record detection statistics
		prometheusMetrics.ServerTypeDetected.WithLabelValues(
			serverType,
			"production",
			prometheusMetrics.accuracyLabel(metrics.F1Score)).Add(float64(metrics.CorrectCount))
	}
}

// accuracyLabel converts F1 score to accuracy label
func (pm *PrometheusMetrics) accuracyLabel(f1Score float64) string {
	if f1Score >= 0.95 {
		return "excellent"
	} else if f1Score >= 0.85 {
		return "good"
	} else if f1Score >= 0.70 {
		return "acceptable"
	} else {
		return "poor"
	}
}

// GetCurrentAccuracy returns current accuracy metrics
func (cim *ContainerIntelligenceMetrics) GetCurrentAccuracy() (float64, time.Time) {
	cim.mutex.RLock()
	defer cim.mutex.RUnlock()
	return cim.lastAccuracy, cim.lastUpdate
}

// Production accuracy validation runner
func (cim *ContainerIntelligenceMetrics) RunAccuracyValidation(ci *ContainerIntelligence, prometheusMetrics *PrometheusMetrics) {
	// Production test cases for continuous accuracy monitoring
	productionTestCases := []TestCase{
		{Image: "nginx:latest", ExpectedType: ServerTypeNginx, Description: "Standard nginx"},
		{Image: "node:18-alpine", ExpectedType: ServerTypeNodeJS, Description: "Node.js Alpine"},
		{Image: "python:3.11", ExpectedType: ServerTypePython, Description: "Python 3.11"},
		{Image: "mysql:8.0", ExpectedType: ServerTypeDatabase, Description: "MySQL database"},
		{Image: "openjdk:11", ExpectedType: ServerTypeJVM, Description: "OpenJDK Java"},
		// Add more production-representative test cases
	}

	results := ci.ValidateDetectionAccuracy(productionTestCases)
	cim.UpdateAccuracyFromTestResults(results, prometheusMetrics)
}
