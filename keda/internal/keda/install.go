// internal/keda/install.go - KEDA installation functionality

package keda

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"

	"github.com/wondermove/keda-mcp-server/internal/config"
	"github.com/wondermove/keda-mcp-server/pkg/k8s"
)

// Installer handles KEDA installation
type Installer struct {
	client *k8s.Client
	config *config.KEDAConfig
}

// NewInstaller creates a new KEDA installer
func NewInstaller(client *k8s.Client, kedaConfig *config.KEDAConfig) *Installer {
	return &Installer{
		client: client,
		config: kedaConfig,
	}
}

// InstallResult represents installation result
type InstallResult struct {
	Success     bool     `json:"success"`
	Message     string   `json:"message"`
	CoreVersion string   `json:"coreVersion,omitempty"`
	HTTPVersion string   `json:"httpVersion,omitempty"`
	Warnings    []string `json:"warnings,omitempty"`
}

// Install installs KEDA core and HTTP add-on
func (i *Installer) Install(ctx context.Context, kubernetesVersion string) (*InstallResult, error) {
	log.Printf("Starting KEDA installation...")

	result := &InstallResult{}

	// Check if kubectl and helm are available
	if err := i.checkPrerequisites(); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Prerequisites check failed: %v", err)
		return result, nil
	}

	// Create namespace if it doesn't exist
	if err := i.ensureNamespace(ctx); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("Failed to create namespace: %v", err)
		return result, nil
	}

	// Install KEDA core
	coreVersion, err := i.installKEDACore(ctx, kubernetesVersion)
	if err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("KEDA core installation failed: %v", err)
		return result, nil
	}
	result.CoreVersion = coreVersion

	// Install HTTP add-on if enabled
	if i.config.HTTPAddon.Enabled {
		httpVersion, err := i.installHTTPAddon(ctx)
		if err != nil {
			result.Warnings = append(result.Warnings, fmt.Sprintf("HTTP add-on installation failed: %v", err))
		} else {
			result.HTTPVersion = httpVersion
		}
	}

	// Wait for components to be ready
	if err := i.waitForComponents(ctx, 5*time.Minute); err != nil {
		result.Success = false
		result.Message = fmt.Sprintf("KEDA components not ready: %v", err)
		return result, nil
	}

	result.Success = true
	result.Message = "KEDA installation completed successfully"
	log.Printf("KEDA installation completed successfully")

	return result, nil
}

// checkPrerequisites checks if required tools are available
func (i *Installer) checkPrerequisites() error {
	// Check kubectl
	if _, err := exec.LookPath("kubectl"); err != nil {
		return fmt.Errorf("kubectl not found in PATH")
	}

	// Check helm
	if _, err := exec.LookPath("helm"); err != nil {
		return fmt.Errorf("helm not found in PATH")
	}

	return nil
}

// ensureNamespace creates KEDA namespace if it doesn't exist
func (i *Installer) ensureNamespace(ctx context.Context) error {
	log.Printf("Ensuring namespace %s exists...", i.config.Namespace)

	cmd := exec.CommandContext(ctx, "kubectl", "create", "namespace", i.config.Namespace, "--dry-run=client", "-o", "yaml")
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("failed to generate namespace YAML: %w", err)
	}

	cmd = exec.CommandContext(ctx, "kubectl", "apply", "-f", "-")
	cmd.Stdin = strings.NewReader(string(output))
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("failed to create namespace: %w", err)
	}

	log.Printf("Namespace %s is ready", i.config.Namespace)
	return nil
}

// installKEDACore installs KEDA core components using Helm
func (i *Installer) installKEDACore(ctx context.Context, kubernetesVersion string) (string, error) {
	log.Printf("Installing KEDA core...")

	// Add KEDA Helm repository
	cmd := exec.CommandContext(ctx, "helm", "repo", "add", "kedacore", "https://kedacore.github.io/charts")
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("failed to add KEDA helm repo: %w", err)
	}

	// Update repo
	cmd = exec.CommandContext(ctx, "helm", "repo", "update")
	if err := cmd.Run(); err != nil {
		log.Printf("Warning: helm repo update failed: %v", err)
	}

	// Determine version
	version := i.config.Version.Core
	if i.config.Version.AutoDetect && kubernetesVersion != "" {
		version = i.selectKEDAVersion(kubernetesVersion)
	}

	// Install KEDA
	args := []string{
		"upgrade", "--install", "keda", "kedacore/keda",
		"--namespace", i.config.Namespace,
		"--version", version,
		"--wait",
		"--timeout", "300s",
	}

	cmd = exec.CommandContext(ctx, "helm", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("helm install failed: %w, output: %s", err, output)
	}

	log.Printf("KEDA core v%s installed successfully", version)
	return version, nil
}

// installHTTPAddon installs KEDA HTTP add-on
func (i *Installer) installHTTPAddon(ctx context.Context) (string, error) {
	log.Printf("Installing KEDA HTTP add-on...")

	version := i.config.Version.HTTPAddon

	args := []string{
		"upgrade", "--install", "keda-http-addon", "kedacore/keda-add-ons-http",
		"--namespace", i.config.Namespace,
		"--version", version,
		"--wait",
		"--timeout", "300s",
	}

	cmd := exec.CommandContext(ctx, "helm", args...)
	output, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("HTTP add-on helm install failed: %w, output: %s", err, output)
	}

	log.Printf("KEDA HTTP add-on v%s installed successfully", version)
	return version, nil
}

// selectKEDAVersion selects appropriate KEDA version based on Kubernetes version
func (i *Installer) selectKEDAVersion(k8sVersion string) string {
	// Simple version mapping - in production this should be more sophisticated
	switch {
	case strings.HasPrefix(k8sVersion, "1.29"):
		return "2.16.0"
	case strings.HasPrefix(k8sVersion, "1.28"):
		return "2.15.0"
	case strings.HasPrefix(k8sVersion, "1.27"):
		return "2.14.0"
	default:
		return i.config.Version.Core
	}
}

// waitForComponents waits for KEDA components to be ready
func (i *Installer) waitForComponents(ctx context.Context, timeout time.Duration) error {
	log.Printf("Waiting for KEDA components to be ready...")

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	statusChecker := NewStatusChecker(i.client, i.config.Namespace)

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return fmt.Errorf("timeout waiting for components to be ready")
		case <-ticker.C:
			result, err := statusChecker.CheckStatus(ctx)
			if err != nil {
				log.Printf("Status check failed: %v", err)
				continue
			}

			if result.CoreHealthy && (!i.config.HTTPAddon.Enabled || result.HTTPAddonHealthy) {
				log.Printf("All KEDA components are ready")
				return nil
			}

			log.Printf("Waiting for components... Core: %v, HTTP: %v", result.CoreHealthy, result.HTTPAddonHealthy)
		}
	}
}
