#!/bin/bash

# KEDA Zero Scaling Test Environment Deployment Script
# ====================================================
# Deploys 5 test pods with specific configurations for KEDA testing
#
# Pod Configuration:
# - Pod A: Persistent (tier=standard, nginx:alpine, port 8080)
# - Pod B: Persistent (tier=performance, httpbin, port 8081)  
# - Pod C: Zero scaling (tier=standard, Traffic1 entry, port 8082)
# - Pod D: Zero scaling (tier=performance, Traffic1 chain, port 8083)
# - Pod E: Zero scaling (tier=performance, Traffic2 independent, port 8084)

set -euo pipefail

# Colors for output
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m' # No Color

# Configuration
NAMESPACE="${NAMESPACE:-default}"
MANIFEST_DIR="$(dirname "$0")/../manifests"
DRY_RUN="${DRY_RUN:-false}"

echo -e "${BLUE}===============================================${NC}"
echo -e "${BLUE} KEDA Zero Scaling Test Environment Deployer ${NC}"
echo -e "${BLUE}===============================================${NC}"

# Function to print status
print_status() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Function to check prerequisites
check_prerequisites() {
    print_status "Checking prerequisites..."
    
    # Check kubectl
    if ! command -v kubectl &> /dev/null; then
        print_error "kubectl is not installed"
        exit 1
    fi
    
    # Check cluster connection
    if ! kubectl cluster-info &> /dev/null; then
        print_error "Cannot connect to Kubernetes cluster"
        exit 1
    fi
    
    # Check namespace
    if ! kubectl get namespace "$NAMESPACE" &> /dev/null; then
        print_warning "Namespace '$NAMESPACE' does not exist. Creating..."
        kubectl create namespace "$NAMESPACE"
    fi
    
    print_status "Prerequisites check passed"
}

# Function to check node labels
check_node_labels() {
    print_status "Checking node labels..."
    
    # Check for tier=standard nodes
    standard_nodes=$(kubectl get nodes -l tier=standard --no-headers 2>/dev/null | wc -l)
    if [ "$standard_nodes" -eq 0 ]; then
        print_warning "No nodes with tier=standard label found"
        print_warning "Run: kubectl label node <node-name> tier=standard"
        print_warning "Pods A and C will remain in Pending state until labeled"
    else
        print_status "Found $standard_nodes node(s) with tier=standard"
    fi
    
    # Check for tier=performance nodes
    performance_nodes=$(kubectl get nodes -l tier=performance --no-headers 2>/dev/null | wc -l)
    if [ "$performance_nodes" -eq 0 ]; then
        print_warning "No nodes with tier=performance label found"
        print_warning "Run: kubectl label node <node-name> tier=performance"
        print_warning "Pods B, D, and E will remain in Pending state until labeled"
    else
        print_status "Found $performance_nodes node(s) with tier=performance"
    fi
}

# Function to deploy individual pod
deploy_pod() {
    local pod_name="$1"
    local manifest_file="$2"
    local description="$3"
    
    print_status "Deploying $pod_name - $description"
    
    if [ "$DRY_RUN" = "true" ]; then
        kubectl apply -f "$manifest_file" --dry-run=client -n "$NAMESPACE"
    else
        kubectl apply -f "$manifest_file" -n "$NAMESPACE"
    fi
    
    if [ $? -eq 0 ]; then
        print_status "$pod_name deployed successfully"
    else
        print_error "Failed to deploy $pod_name"
        return 1
    fi
}

# Function to deploy all pods
deploy_all_pods() {
    print_status "Deploying all pods..."
    
    # Option 1: Deploy individual manifests
    if [ "$1" = "individual" ]; then
        deploy_pod "Pod A" "$MANIFEST_DIR/pod-a-persistent.yaml" "Persistent App (tier=standard, port 8080)"
        deploy_pod "Pod B" "$MANIFEST_DIR/pod-b-persistent.yaml" "Persistent App (tier=performance, port 8081)"
        deploy_pod "Pod C" "$MANIFEST_DIR/pod-c-zero-traffic1-entry.yaml" "Zero Scaling Traffic1 Entry (port 8082)"
        deploy_pod "Pod D" "$MANIFEST_DIR/pod-d-zero-traffic1-chain.yaml" "Zero Scaling Traffic1 Chain (port 8083)"
        deploy_pod "Pod E" "$MANIFEST_DIR/pod-e-zero-traffic2-independent.yaml" "Zero Scaling Traffic2 Independent (port 8084)"
    
    # Option 2: Deploy combined manifest
    else
        print_status "Deploying combined manifest..."
        if [ "$DRY_RUN" = "true" ]; then
            kubectl apply -f "$MANIFEST_DIR/all-pods-combined.yaml" --dry-run=client -n "$NAMESPACE"
        else
            kubectl apply -f "$MANIFEST_DIR/all-pods-combined.yaml" -n "$NAMESPACE"
        fi
    fi
}

# Function to validate deployment
validate_deployment() {
    print_status "Validating deployment..."
    
    # Wait for persistent pods to be ready
    print_status "Waiting for persistent pods to be ready..."
    kubectl wait --for=condition=Available deployment/persistent-app-a -n "$NAMESPACE" --timeout=120s
    kubectl wait --for=condition=Available deployment/persistent-app-b -n "$NAMESPACE" --timeout=120s
    
    # Check zero scaling pods (should be 0 replicas)
    print_status "Checking zero scaling deployments..."
    
    local zero_pods=("zero-app-c" "zero-app-d" "zero-app-e")
    for pod in "${zero_pods[@]}"; do
        replicas=$(kubectl get deployment "$pod" -n "$NAMESPACE" -o jsonpath='{.spec.replicas}')
        if [ "$replicas" -eq 0 ]; then
            print_status "$pod: Correct zero scaling configuration (replicas: $replicas)"
        else
            print_warning "$pod: Expected 0 replicas, found $replicas"
        fi
    done
    
    # Show deployment status
    print_status "Deployment Status:"
    kubectl get deployments -n "$NAMESPACE" -o wide
    
    print_status "Service Status:"
    kubectl get services -n "$NAMESPACE" -o wide
}

# Function to test connectivity
test_connectivity() {
    print_status "Testing service connectivity..."
    
    # Test persistent services
    local services=("persistent-app-a-service:8080" "persistent-app-b-service:8081")
    
    for service in "${services[@]}"; do
        print_status "Testing $service..."
        if kubectl run test-pod --image=curlimages/curl --rm -i --restart=Never --command -- curl -s "http://$service/" > /dev/null 2>&1; then
            print_status "$service: OK"
        else
            print_warning "$service: Connection failed (may be normal during startup)"
        fi
    done
}

# Function to show usage
show_usage() {
    echo "Usage: $0 [OPTIONS]"
    echo ""
    echo "Options:"
    echo "  -h, --help           Show this help message"
    echo "  -n, --namespace      Kubernetes namespace (default: default)"
    echo "  -d, --dry-run        Perform dry run without applying manifests"
    echo "  -i, --individual     Deploy individual manifests instead of combined"
    echo "  -v, --validate-only  Only validate existing deployment"
    echo "  -t, --test           Test connectivity after deployment"
    echo ""
    echo "Environment Variables:"
    echo "  NAMESPACE=<namespace>   Override default namespace"
    echo "  DRY_RUN=true           Enable dry run mode"
    echo ""
    echo "Examples:"
    echo "  $0                           # Deploy all pods using combined manifest"
    echo "  $0 -i                        # Deploy using individual manifests"
    echo "  $0 -n keda-test             # Deploy to keda-test namespace"
    echo "  $0 -d                        # Dry run deployment"
    echo "  $0 -v                        # Validate existing deployment"
}

# Function to clean up deployment
cleanup_deployment() {
    print_status "Cleaning up existing deployment..."
    
    # Delete deployments
    kubectl delete deployment --all -n "$NAMESPACE" --ignore-not-found=true
    
    # Delete services
    kubectl delete service --all -n "$NAMESPACE" --ignore-not-found=true
    
    # Delete configmaps
    kubectl delete configmap --all -n "$NAMESPACE" --ignore-not-found=true
    
    print_status "Cleanup completed"
}

# Main execution
main() {
    local deploy_mode="combined"
    local validate_only=false
    local test_connectivity_flag=false
    local cleanup_flag=false
    
    # Parse command line arguments
    while [[ $# -gt 0 ]]; do
        case $1 in
            -h|--help)
                show_usage
                exit 0
                ;;
            -n|--namespace)
                NAMESPACE="$2"
                shift 2
                ;;
            -d|--dry-run)
                DRY_RUN=true
                shift
                ;;
            -i|--individual)
                deploy_mode="individual"
                shift
                ;;
            -v|--validate-only)
                validate_only=true
                shift
                ;;
            -t|--test)
                test_connectivity_flag=true
                shift
                ;;
            -c|--cleanup)
                cleanup_flag=true
                shift
                ;;
            *)
                print_error "Unknown option: $1"
                show_usage
                exit 1
                ;;
        esac
    done
    
    # Execute cleanup if requested
    if [ "$cleanup_flag" = true ]; then
        cleanup_deployment
        exit 0
    fi
    
    # Execute validation only if requested
    if [ "$validate_only" = true ]; then
        validate_deployment
        exit 0
    fi
    
    # Main deployment flow
    check_prerequisites
    check_node_labels
    
    if [ "$DRY_RUN" = true ]; then
        print_status "DRY RUN MODE - No changes will be applied"
    fi
    
    deploy_all_pods "$deploy_mode"
    
    if [ "$DRY_RUN" != true ]; then
        validate_deployment
        
        if [ "$test_connectivity_flag" = true ]; then
            test_connectivity
        fi
        
        print_status "Deployment completed successfully!"
        echo ""
        echo -e "${BLUE}Service Access Information:${NC}"
        echo "- Pod A (Persistent):    http://persistent-app-a-service:8080"
        echo "- Pod B (Persistent):    http://persistent-app-b-service:8081"
        echo "- Pod C (Zero Traffic1): http://zero-app-c-service:8082 (scaled to 0)"
        echo "- Pod D (Zero Traffic1): http://zero-app-d-service:8083 (scaled to 0)"
        echo "- Pod E (Zero Traffic2): http://zero-app-e-service:8084 (scaled to 0)"
        echo ""
        echo -e "${YELLOW}Next Steps:${NC}"
        echo "1. Configure KEDA ScaledObjects for zero scaling pods (C, D, E)"
        echo "2. Set up traffic generators for testing"
        echo "3. Monitor scaling behavior"
    fi
}

# Execute main function with all arguments
main "$@"