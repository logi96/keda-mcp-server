// internal/keda/apply.go - KEDA zero scaling application functionality (adapted from existing code)

package keda

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	"github.com/wondermove/keda-mcp-server/internal/config"
	"github.com/wondermove/keda-mcp-server/pkg/k8s"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Applier handles KEDA zero scaling application
type Applier struct {
	client *k8s.Client
	config *config.KEDAConfig
}

// NewApplier creates a new KEDA applier
func NewApplier(client *k8s.Client, kedaConfig *config.KEDAConfig) *Applier {
	return &Applier{
		client: client,
		config: kedaConfig,
	}
}

// ApplyResult represents application result
type ApplyResult struct {
	Success                 bool   `json:"success"`
	Message                 string `json:"message"`
	HTTPScaledObjectCreated bool   `json:"httpScaledObjectCreated"`
	ServiceUpdated          bool   `json:"serviceUpdated"`
	Namespace               string `json:"namespace"`
	Deployment              string `json:"deployment"`
}

// ApplyZeroScaling applies zero scaling to a deployment
func (a *Applier) ApplyZeroScaling(ctx context.Context, namespace, deploymentName string) (*ApplyResult, error) {
	log.Printf("Applying zero scaling to deployment %s/%s", namespace, deploymentName)

	result := &ApplyResult{
		Namespace:  namespace,
		Deployment: deploymentName,
	}

	// 1. Get deployment
	deployment, err := a.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, deploymentName, metav1.GetOptions{})
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to get deployment: %v", err)
		return result, nil
	}

	// 2. Find related service
	service, err := a.findRelatedService(ctx, deployment)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to find related service: %v", err)
		return result, nil
	}

	// 3. Update service with KEDA annotation
	if err := a.updateServiceForZeroResource(ctx, service); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to update service: %v", err)
		return result, nil
	}
	result.ServiceUpdated = true

	// 4. Create HTTPScaledObject
	if err := a.createHTTPScaledObject(ctx, deployment, service); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to create HTTPScaledObject: %v", err)
		return result, nil
	}
	result.HTTPScaledObjectCreated = true

	result.Success = true
	result.Message = "Zero scaling applied successfully"
	log.Printf("Zero scaling applied successfully to %s/%s", namespace, deploymentName)

	return result, nil
}

// findRelatedService finds the service associated with a deployment (adapted from existing code)
func (a *Applier) findRelatedService(ctx context.Context, deployment *appsv1.Deployment) (*corev1.Service, error) {
	// Get deployment labels to match with service selector
	deploymentLabels := deployment.Spec.Selector.MatchLabels

	// List services in the same namespace
	services, err := a.client.Clientset.CoreV1().Services(deployment.Namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, fmt.Errorf("failed to list services: %w", err)
	}

	// Find service with matching selector
	for _, service := range services.Items {
		if a.serviceMatchesDeployment(&service, deploymentLabels) {
			return &service, nil
		}
	}

	return nil, fmt.Errorf("no service found for deployment %s", deployment.Name)
}

// serviceMatchesDeployment checks if service selector matches deployment labels
func (a *Applier) serviceMatchesDeployment(service *corev1.Service, deploymentLabels map[string]string) bool {
	if len(service.Spec.Selector) == 0 {
		return false
	}

	// Check if all service selector labels match deployment labels
	for key, value := range service.Spec.Selector {
		if deploymentLabels[key] != value {
			return false
		}
	}

	return true
}

// updateServiceForZeroResource configures service to route traffic through HTTP Interceptor (CRITICAL FIX)
func (a *Applier) updateServiceForZeroResource(ctx context.Context, service *corev1.Service) error {
	log.Printf("🔧 Configuring service %s/%s for HTTP Interceptor routing", service.Namespace, service.Name)

	if service.Annotations == nil {
		service.Annotations = make(map[string]string)
	}

	// 1. Add all required KEDA HTTP annotations
	service.Annotations["keda.sh/http-interceptor-enabled"] = "true"
	service.Annotations["keda.sh/http-scaledobject"] = service.Name + "-scaledobject"
	service.Annotations["keda.sh/http-interceptor-proxy-host"] = "keda-add-ons-http-interceptor-proxy.keda.svc.cluster.local"
	service.Annotations["keda.sh/http-interceptor-timeout"] = "30s"

	// 2. 🚨 CRITICAL: Backup original selector before modifying
	if _, exists := service.Annotations["keda.sh/original-selector"]; !exists {
		originalSelectorJSON := a.selectorToJSON(service.Spec.Selector)
		service.Annotations["keda.sh/original-selector"] = originalSelectorJSON
		log.Printf("💾 Backed up original selector: %s", originalSelectorJSON)
	}

	// 3. 🚨 MOST CRITICAL: Route Service to HTTP Interceptor instead of original pods
	log.Printf("🔄 Routing service to HTTP Interceptor proxy...")
	service.Spec.Selector = map[string]string{
		"app.kubernetes.io/name":     "keda-add-ons-http-interceptor",
		"app.kubernetes.io/instance": "keda-add-ons-http",
	}

	// 4. Update service with new routing
	_, err := a.client.Clientset.CoreV1().Services(service.Namespace).Update(ctx, service, metav1.UpdateOptions{})
	if err != nil {
		return fmt.Errorf("failed to update service for HTTP Interceptor routing: %w", err)
	}

	log.Printf("✅ Service successfully routed to HTTP Interceptor: %s/%s", service.Namespace, service.Name)
	return nil
}

// createHTTPScaledObject creates HTTPScaledObject for zero scaling (adapted from existing code)
func (a *Applier) createHTTPScaledObject(ctx context.Context, deployment *appsv1.Deployment, service *corev1.Service) error {
	log.Printf("Creating HTTPScaledObject for deployment %s/%s", deployment.Namespace, deployment.Name)

	// Extract service port
	servicePort := a.extractServicePort(service)

	// Calculate max replicas from deployment spec
	maxReplicas := a.config.Scaling.DefaultMaxReplicas
	if deployment.Spec.Replicas != nil && *deployment.Spec.Replicas > maxReplicas {
		maxReplicas = *deployment.Spec.Replicas
	}

	// Create HTTPScaledObject with HTTP Interceptor integration (CRITICAL FIX)
	httpScaledObject := &unstructured.Unstructured{
		Object: map[string]interface{}{
			"apiVersion": "http.keda.sh/v1alpha1",
			"kind":       "HTTPScaledObject",
			"metadata": map[string]interface{}{
				"name":      deployment.Name + "-httpscaledobject",
				"namespace": deployment.Namespace,
				"labels": map[string]interface{}{
					"app":                          deployment.Name,
					"app.kubernetes.io/name":       "keda-http-scaledobject",
					"app.kubernetes.io/part-of":    "keda",
					"app.kubernetes.io/managed-by": "keda-mcp-server",
				},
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
					"min": a.config.Scaling.DefaultMinReplicas, // Zero scaling (0)
					"max": maxReplicas,
				},
				"targetPendingRequests": a.config.Scaling.TargetConcurrency,
				"scaledownPeriod":       a.config.Scaling.ScaledownPeriod,

				// 🚨 CRITICAL: HTTP Interceptor integration settings
				"interceptor": map[string]interface{}{
					"proxyService": map[string]interface{}{
						"name":      "keda-add-ons-http-interceptor-proxy",
						"namespace": "keda",
						"port":      8080,
					},
					"admin": map[string]interface{}{
						"service":   "keda-add-ons-http-interceptor-admin",
						"namespace": "keda",
						"port":      9090,
					},
				},

				// HTTP Add-on specific configuration
				"pathPrefixes": []interface{}{"/"},
				"hosts":        []interface{}{service.Name + "." + service.Namespace + ".svc.cluster.local"},
			},
		},
	}

	// Use dynamic client to create HTTPScaledObject
	gvr := schema.GroupVersionResource{
		Group:    "http.keda.sh",
		Version:  "v1alpha1",
		Resource: "httpscaledobjects",
	}

	// HTTPScaledObject name includes suffix for clarity
	httpScaledObjectName := deployment.Name + "-httpscaledobject"

	// Check if HTTPScaledObject already exists
	_, err := a.client.DynamicClient.Resource(gvr).Namespace(deployment.Namespace).Get(ctx, httpScaledObjectName, metav1.GetOptions{})
	if err == nil {
		// Already exists - update it
		_, err = a.client.DynamicClient.Resource(gvr).Namespace(deployment.Namespace).Update(ctx, httpScaledObject, metav1.UpdateOptions{})
		if err != nil {
			return fmt.Errorf("failed to update HTTPScaledObject: %w", err)
		}
		log.Printf("✅ HTTPScaledObject updated: %s/%s", deployment.Namespace, httpScaledObjectName)
		return nil
	} else if !errors.IsNotFound(err) {
		return fmt.Errorf("failed to check existing HTTPScaledObject: %w", err)
	}

	// Create new HTTPScaledObject
	_, err = a.client.DynamicClient.Resource(gvr).Namespace(deployment.Namespace).Create(ctx, httpScaledObject, metav1.CreateOptions{})
	if err != nil {
		return fmt.Errorf("failed to create HTTPScaledObject: %w", err)
	}

	log.Printf("✅ HTTPScaledObject created with HTTP Interceptor integration: %s/%s", deployment.Namespace, httpScaledObjectName)
	return nil
}

// extractServicePort extracts the first port from service (adapted from existing code)
func (a *Applier) extractServicePort(service *corev1.Service) int32 {
	if len(service.Spec.Ports) > 0 {
		return service.Spec.Ports[0].Port
	}
	return 80 // Default port
}

// selectorToJSON converts service selector map to JSON string for backup
func (a *Applier) selectorToJSON(selector map[string]string) string {
	if selector == nil {
		return "{}"
	}

	jsonBytes, err := json.Marshal(selector)
	if err != nil {
		log.Printf("⚠️ Failed to marshal selector to JSON, using empty object: %v", err)
		return "{}"
	}

	return string(jsonBytes)
}
