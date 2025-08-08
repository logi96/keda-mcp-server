// internal/keda/status.go - KEDA status checking functionality (adapted from existing code)

package keda

import (
	"context"
	"fmt"
	"log"

	"github.com/wondermove/keda-mcp-server/pkg/k8s"

	appsv1 "k8s.io/api/apps/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// StatusChecker handles KEDA status validation
type StatusChecker struct {
	client    *k8s.Client
	namespace string
}

// NewStatusChecker creates a new KEDA status checker
func NewStatusChecker(client *k8s.Client, namespace string) *StatusChecker {
	return &StatusChecker{
		client:    client,
		namespace: namespace,
	}
}

// StatusResult represents KEDA component status
type StatusResult struct {
	CoreHealthy      bool            `json:"coreHealthy"`
	HTTPAddonHealthy bool            `json:"httpAddonHealthy"`
	Issues           []string        `json:"issues,omitempty"`
	ComponentStatus  map[string]bool `json:"componentStatus"`
}

// CheckStatus performs comprehensive KEDA status check
func (s *StatusChecker) CheckStatus(ctx context.Context) (*StatusResult, error) {
	result := &StatusResult{
		ComponentStatus: make(map[string]bool),
		Issues:          []string{},
	}

	log.Printf("Checking KEDA status in namespace: %s", s.namespace)

	// Check KEDA core components
	coreHealthy, coreIssues := s.checkKedaCoreStatus(ctx, result)
	result.CoreHealthy = coreHealthy
	result.Issues = append(result.Issues, coreIssues...)

	// Check HTTP add-on components
	httpHealthy, httpIssues := s.checkHttpAddonStatus(ctx, result)
	result.HTTPAddonHealthy = httpHealthy
	result.Issues = append(result.Issues, httpIssues...)

	return result, nil
}

// checkKedaCoreStatus checks KEDA core components
func (s *StatusChecker) checkKedaCoreStatus(ctx context.Context, result *StatusResult) (bool, []string) {
	log.Printf("Checking KEDA core component status...")

	coreDeployments := []string{
		"keda-operator",
		"keda-operator-metrics-apiserver",
		"keda-admission-webhooks",
	}

	coreHealthy := true
	var issues []string

	// Check deployments
	for _, deployName := range coreDeployments {
		if err := s.checkDeployment(ctx, s.namespace, deployName); err != nil {
			log.Printf("KEDA core component check failed - %s: %v", deployName, err)
			coreHealthy = false
			issues = append(issues, fmt.Sprintf("Core component %s: %v", deployName, err))
			result.ComponentStatus[deployName] = false
		} else {
			log.Printf("KEDA deployment %s is healthy", deployName)
			result.ComponentStatus[deployName] = true
		}
	}

	// Check critical core CRDs
	coreCRDs := []string{
		"scaledobjects.keda.sh",
		"scaledjobs.keda.sh",
		"triggerauthentications.keda.sh",
	}

	if err := s.checkCRDs(ctx, coreCRDs); err != nil {
		log.Printf("KEDA core CRDs check failed: %v", err)
		coreHealthy = false
		issues = append(issues, fmt.Sprintf("Core CRDs: %v", err))
	}

	if coreHealthy {
		log.Printf("All KEDA core components are healthy")
	} else {
		log.Printf("Some KEDA core components are not healthy")
	}

	return coreHealthy, issues
}

// checkHttpAddonStatus checks KEDA HTTP add-on components
func (s *StatusChecker) checkHttpAddonStatus(ctx context.Context, result *StatusResult) (bool, []string) {
	log.Printf("Checking KEDA HTTP add-on component status...")

	httpDeployments := []string{
		"keda-add-ons-http-controller-manager",
		"keda-add-ons-http-external-scaler",
		"keda-add-ons-http-interceptor",
	}

	addonHealthy := true
	var issues []string

	// Check HTTP add-on deployments
	for _, deployName := range httpDeployments {
		if err := s.checkDeployment(ctx, s.namespace, deployName); err != nil {
			log.Printf("KEDA HTTP add-on check failed - %s: %v", deployName, err)
			addonHealthy = false
			issues = append(issues, fmt.Sprintf("HTTP add-on %s: %v", deployName, err))
			result.ComponentStatus[deployName] = false
		} else {
			log.Printf("KEDA HTTP add-on deployment %s is healthy", deployName)
			result.ComponentStatus[deployName] = true
		}
	}

	// Check HTTP add-on CRDs
	httpCRDs := []string{
		"httpscaledobjects.http.keda.sh",
	}

	if err := s.checkCRDs(ctx, httpCRDs); err != nil {
		log.Printf("KEDA HTTP add-on CRDs check failed: %v", err)
		addonHealthy = false
		issues = append(issues, fmt.Sprintf("HTTP add-on CRDs: %v", err))
	}

	if addonHealthy {
		log.Printf("All KEDA HTTP add-on components are healthy")
	} else {
		log.Printf("Some KEDA HTTP add-on components are not healthy")
	}

	return addonHealthy, issues
}

// checkDeployment checks if a deployment is ready (adapted from existing code)
func (s *StatusChecker) checkDeployment(ctx context.Context, namespace, name string) error {
	deployment, err := s.client.Clientset.AppsV1().Deployments(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("failed to get deployment: %w", err)
	}

	if !isDeploymentReady(deployment) {
		return fmt.Errorf("deployment is not ready: %s", getDeploymentStatus(deployment))
	}

	return nil
}

// checkCRDs verifies CRDs are installed (adapted from existing code)
func (s *StatusChecker) checkCRDs(ctx context.Context, crdNames []string) error {
	gvr := schema.GroupVersionResource{
		Group:    "apiextensions.k8s.io",
		Version:  "v1",
		Resource: "customresourcedefinitions",
	}

	for _, crdName := range crdNames {
		crd, err := s.client.DynamicClient.Resource(gvr).Get(ctx, crdName, metav1.GetOptions{})
		if err != nil {
			return fmt.Errorf("CRD %s not found: %w", crdName, err)
		}

		if !isCRDReady(crd) {
			return fmt.Errorf("CRD %s is not ready", crdName)
		}
	}

	return nil
}

// Helper functions (adapted from existing code)

func isDeploymentReady(deployment *appsv1.Deployment) bool {
	return deployment.Status.ReadyReplicas == deployment.Status.Replicas &&
		deployment.Status.Replicas > 0 &&
		deployment.Generation == deployment.Status.ObservedGeneration
}

func getDeploymentStatus(deployment *appsv1.Deployment) string {
	return fmt.Sprintf("ready: %d/%d, updated: %d, available: %d",
		deployment.Status.ReadyReplicas,
		deployment.Status.Replicas,
		deployment.Status.UpdatedReplicas,
		deployment.Status.AvailableReplicas)
}

func isCRDReady(crd *unstructured.Unstructured) bool {
	conditions, found, err := unstructured.NestedSlice(crd.Object, "status", "conditions")
	if err != nil || !found {
		return false
	}

	for _, condition := range conditions {
		condMap, ok := condition.(map[string]interface{})
		if !ok {
			continue
		}

		if condType, ok := condMap["type"].(string); ok && condType == "Established" {
			if status, ok := condMap["status"].(string); ok && status == "True" {
				return true
			}
		}
	}

	return false
}
