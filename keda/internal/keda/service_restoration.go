// internal/keda/service_restoration.go - Service restoration from KEDA zero scaling

package keda

import (
	"context"
	"encoding/json"
	"fmt"
	"log"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// RestoreServiceFromZeroResource restores service to original state when removing zero scaling
func (a *Applier) RestoreServiceFromZeroResource(ctx context.Context, service *corev1.Service) error {
	log.Printf("🔄 Restoring service %s/%s from HTTP Interceptor routing", service.Namespace, service.Name)

	// 1. Check if service has KEDA annotations
	if service.Annotations == nil {
		log.Printf("⚠️ Service has no annotations, nothing to restore")
		return nil
	}

	// 2. Get backup original selector
	originalSelectorStr, exists := service.Annotations["keda.sh/original-selector"]
	if !exists {
		return fmt.Errorf("original selector backup not found in annotations - cannot restore service")
	}

	// 3. Parse original selector from JSON
	var originalSelector map[string]string
	if err := json.Unmarshal([]byte(originalSelectorStr), &originalSelector); err != nil {
		return fmt.Errorf("failed to unmarshal original selector JSON '%s': %w", originalSelectorStr, err)
	}

	log.Printf("💾 Restoring original selector: %v", originalSelector)

	// 4. Restore service selector to original
	service.Spec.Selector = originalSelector

	// 5. Remove all KEDA HTTP-related annotations
	delete(service.Annotations, "keda.sh/http-interceptor-enabled")
	delete(service.Annotations, "keda.sh/http-scaledobject")
	delete(service.Annotations, "keda.sh/http-interceptor-proxy-host")
	delete(service.Annotations, "keda.sh/http-interceptor-timeout")
	delete(service.Annotations, "keda.sh/original-selector")

	// 6. Update service with restored configuration
	_, err := a.client.Clientset.CoreV1().Services(service.Namespace).Update(ctx, service, metav1.UpdateOptions{})
	if err != nil {
		return fmt.Errorf("failed to restore service to original state: %w", err)
	}

	log.Printf("✅ Service successfully restored from HTTP Interceptor routing: %s/%s", service.Namespace, service.Name)
	return nil
}

// RemoveResult represents the result of zero scaling removal
type RemoveResult struct {
	Success                 bool   `json:"success"`
	Message                 string `json:"message"`
	HTTPScaledObjectDeleted bool   `json:"httpScaledObjectDeleted"`
	ServiceRestored         bool   `json:"serviceRestored"`
	Namespace               string `json:"namespace"`
	Deployment              string `json:"deployment"`
}

// ValidateServiceRestoration validates that service restoration was successful
func (a *Applier) ValidateServiceRestoration(ctx context.Context, namespace, serviceName string, expectedSelector map[string]string) error {
	log.Printf("🔍 Validating service restoration: %s/%s", namespace, serviceName)

	// Get current service
	service, err := a.client.Clientset.CoreV1().Services(namespace).Get(ctx, serviceName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get service for validation: %w", err)
	}

	// Check if selector was properly restored
	if !a.selectorsMatch(service.Spec.Selector, expectedSelector) {
		return fmt.Errorf("service selector validation failed - expected: %v, actual: %v",
			expectedSelector, service.Spec.Selector)
	}

	// Check if KEDA annotations were removed
	if service.Annotations != nil {
		kedaAnnotations := []string{
			"keda.sh/http-interceptor-enabled",
			"keda.sh/http-scaledobject",
			"keda.sh/http-interceptor-proxy-host",
			"keda.sh/http-interceptor-timeout",
			"keda.sh/original-selector",
		}

		for _, annotation := range kedaAnnotations {
			if _, exists := service.Annotations[annotation]; exists {
				return fmt.Errorf("KEDA annotation '%s' was not properly removed from service", annotation)
			}
		}
	}

	log.Printf("✅ Service restoration validation passed: %s/%s", namespace, serviceName)
	return nil
}

// selectorsMatch checks if two selector maps are identical
func (a *Applier) selectorsMatch(selector1, selector2 map[string]string) bool {
	if len(selector1) != len(selector2) {
		return false
	}

	for key, value := range selector1 {
		if selector2[key] != value {
			return false
		}
	}

	return true
}

// GetOriginalSelectorFromService extracts the original selector from service annotations
func (a *Applier) GetOriginalSelectorFromService(service *corev1.Service) (map[string]string, error) {
	if service.Annotations == nil {
		return nil, fmt.Errorf("service has no annotations")
	}

	originalSelectorStr, exists := service.Annotations["keda.sh/original-selector"]
	if !exists {
		return nil, fmt.Errorf("original selector backup not found in service annotations")
	}

	var originalSelector map[string]string
	if err := json.Unmarshal([]byte(originalSelectorStr), &originalSelector); err != nil {
		return nil, fmt.Errorf("failed to parse original selector JSON: %w", err)
	}

	return originalSelector, nil
}
