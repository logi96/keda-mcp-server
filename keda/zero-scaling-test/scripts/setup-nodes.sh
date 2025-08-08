#!/bin/bash

# KEDA Zero Scaling Node Setup Script
# ===================================
# Labels nodes with appropriate tiers for pod placement:
# - tier=standard: For Pod A and Pod C
# - tier=performance: For Pod B, Pod D, and Pod E

set -euo pipefail

# Colors for output
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
RED='\033[0;31m'
BLUE='\033[0;34m'
NC='\033[0m'

print_status() {
    echo -e "${GREEN}[INFO]${NC} $1"
}

print_warning() {
    echo -e "${YELLOW}[WARN]${NC} $1"
}

print_error() {
    echo -e "${RED}[ERROR]${NC} $1"
}

# Function to check if kubectl is available
check_kubectl() {
    if ! command -v kubectl &> /dev/null; then
        print_error "kubectl is not installed"
        exit 1
    fi
    
    if ! kubectl cluster-info &> /dev/null; then
        print_error "Cannot connect to Kubernetes cluster"
        exit 1
    fi
}

# Function to list all nodes
list_nodes() {
    print_status "Current cluster nodes:"
    kubectl get nodes -o wide
    echo ""
}

# Function to show current node labels
show_node_labels() {
    print_status "Current node labels (tier-related):"
    kubectl get nodes --show-labels | grep -E "(NAME|tier=)" || echo "No tier labels found"
    echo ""
}

# Function to label node with tier
label_node() {
    local node_name="$1"
    local tier="$2"
    
    if kubectl label node "$node_name" "tier=$tier" --overwrite; then
        print_status "Successfully labeled node '$node_name' with tier=$tier"
    else
        print_error "Failed to label node '$node_name'"
        return 1
    fi
}

# Function to automatically detect and label nodes
auto_label_nodes() {
    local nodes
    nodes=$(kubectl get nodes --no-headers -o custom-columns=":metadata.name")
    local node_array=($nodes)
    local node_count=${#node_array[@]}
    
    print_status "Auto-labeling $node_count nodes..."
    
    if [ $node_count -eq 0 ]; then
        print_error "No nodes found in cluster"
        return 1
    elif [ $node_count -eq 1 ]; then
        # Single node: label as both tiers
        print_warning "Single node detected. Labeling as both standard and performance"
        label_node "${node_array[0]}" "standard"
        kubectl label node "${node_array[0]}" "tier-alt=performance" --overwrite
        print_status "Node ${node_array[0]} can run all pods"
    else
        # Multiple nodes: distribute labels
        local standard_count=$(( (node_count + 1) / 2 ))
        local performance_count=$(( node_count - standard_count ))
        
        print_status "Labeling $standard_count nodes as tier=standard"
        for i in $(seq 0 $((standard_count - 1))); do
            label_node "${node_array[$i]}" "standard"
        done
        
        print_status "Labeling $performance_count nodes as tier=performance"
        for i in $(seq $standard_count $((node_count - 1))); do
            label_node "${node_array[$i]}" "performance"
        done
    fi
}

# Function to manually label specific nodes
manual_label_nodes() {
    echo ""
    print_status "Manual node labeling mode"
    
    local nodes
    nodes=$(kubectl get nodes --no-headers -o custom-columns=":metadata.name")
    
    echo "Available nodes:"
    local i=1
    for node in $nodes; do
        echo "  $i) $node"
        ((i++))
    done
    echo ""
    
    # Get standard tier nodes
    echo "Select nodes for tier=standard (Pod A and Pod C will run here):"
    echo "Enter node numbers separated by spaces (e.g., 1 2):"
    read -r standard_nodes
    
    for node_num in $standard_nodes; do
        local node_array=($nodes)
        local node_name="${node_array[$((node_num-1))]}"
        label_node "$node_name" "standard"
    done
    
    echo ""
    # Get performance tier nodes
    echo "Select nodes for tier=performance (Pod B, D, E will run here):"
    echo "Enter node numbers separated by spaces (e.g., 3 4):"
    read -r performance_nodes
    
    for node_num in $performance_nodes; do
        local node_array=($nodes)
        local node_name="${node_array[$((node_num-1))]}"
        label_node "$node_name" "performance"
    done
}

# Function to remove tier labels
remove_labels() {
    print_status "Removing tier labels from all nodes..."
    
    local nodes
    nodes=$(kubectl get nodes --no-headers -o custom-columns=":metadata.name")
    
    for node in $nodes; do
        kubectl label node "$node" "tier-" --ignore-not-found=true
        kubectl label node "$node" "tier-alt-" --ignore-not-found=true
        print_status "Removed tier labels from $node"
    done
}

# Function to validate node setup
validate_setup() {
    print_status "Validating node setup for KEDA zero scaling test..."
    
    # Check for standard tier nodes
    local standard_nodes
    standard_nodes=$(kubectl get nodes -l tier=standard --no-headers 2>/dev/null | wc -l)
    
    if [ "$standard_nodes" -gt 0 ]; then
        print_status "✓ Found $standard_nodes node(s) with tier=standard"
        kubectl get nodes -l tier=standard --no-headers -o custom-columns=":metadata.name" | while read -r node; do
            echo "    - $node (will run Pod A and Pod C)"
        done
    else
        print_warning "✗ No nodes with tier=standard found"
        print_warning "  Pod A (persistent-app-a) and Pod C (zero-app-c) will remain Pending"
    fi
    
    # Check for performance tier nodes
    local performance_nodes
    performance_nodes=$(kubectl get nodes -l tier=performance --no-headers 2>/dev/null | wc -l)
    
    if [ "$performance_nodes" -gt 0 ]; then
        print_status "✓ Found $performance_nodes node(s) with tier=performance"
        kubectl get nodes -l tier=performance --no-headers -o custom-columns=":metadata.name" | while read -r node; do
            echo "    - $node (will run Pod B, Pod D, and Pod E)"
        done
    else
        print_warning "✗ No nodes with tier=performance found"
        print_warning "  Pod B, D, E will remain Pending"
    fi
    
    # Summary
    echo ""
    print_status "Node assignment summary:"
    echo "  Standard tier (tier=standard): Pod A (persistent), Pod C (zero-scaling)"
    echo "  Performance tier (tier=performance): Pod B (persistent), Pod D & E (zero-scaling)"
    
    local total_labeled=$(( standard_nodes + performance_nodes ))
    if [ "$total_labeled" -gt 0 ]; then
        print_status "✓ Node labeling is ready for KEDA zero scaling deployment"
    else
        print_error "✗ No nodes are properly labeled. Run this script with --auto or --manual"
    fi
}

# Function to show usage
show_usage() {
    echo "Usage: $0 [OPTIONS]"
    echo ""
    echo "Node Labeling Options:"
    echo "  --auto           Automatically distribute tier labels across nodes"
    echo "  --manual         Manually select nodes for each tier"
    echo "  --remove         Remove all tier labels"
    echo "  --validate       Check current node labeling status"
    echo "  --show           Show current nodes and labels"
    echo ""
    echo "Information Options:"
    echo "  -h, --help       Show this help message"
    echo "  -l, --list       List all cluster nodes"
    echo ""
    echo "Required Node Configuration:"
    echo "  tier=standard    Nodes for Pod A (persistent) and Pod C (zero-scaling)"
    echo "  tier=performance Nodes for Pod B (persistent), Pod D & E (zero-scaling)"
    echo ""
    echo "Examples:"
    echo "  $0 --auto        # Auto-distribute labels across all nodes"
    echo "  $0 --manual      # Interactively choose nodes for each tier"
    echo "  $0 --validate    # Check if nodes are ready for deployment"
    echo "  $0 --show        # Display current node status"
}

# Main execution
main() {
    local action=""
    
    # Parse command line arguments
    while [[ $# -gt 0 ]]; do
        case $1 in
            -h|--help)
                show_usage
                exit 0
                ;;
            -l|--list)
                action="list"
                shift
                ;;
            --auto)
                action="auto"
                shift
                ;;
            --manual)
                action="manual"
                shift
                ;;
            --remove)
                action="remove"
                shift
                ;;
            --validate)
                action="validate"
                shift
                ;;
            --show)
                action="show"
                shift
                ;;
            *)
                print_error "Unknown option: $1"
                show_usage
                exit 1
                ;;
        esac
    done
    
    # Default to showing help if no action specified
    if [ -z "$action" ]; then
        show_usage
        exit 1
    fi
    
    echo -e "${BLUE}=========================================${NC}"
    echo -e "${BLUE} KEDA Zero Scaling Node Setup Tool     ${NC}"
    echo -e "${BLUE}=========================================${NC}"
    
    # Check kubectl availability
    check_kubectl
    
    # Execute action
    case "$action" in
        list)
            list_nodes
            ;;
        auto)
            list_nodes
            auto_label_nodes
            echo ""
            validate_setup
            ;;
        manual)
            list_nodes
            manual_label_nodes
            echo ""
            validate_setup
            ;;
        remove)
            remove_labels
            echo ""
            show_node_labels
            ;;
        validate)
            validate_setup
            ;;
        show)
            list_nodes
            show_node_labels
            validate_setup
            ;;
        *)
            print_error "Unknown action: $action"
            exit 1
            ;;
    esac
    
    print_status "Node setup operation completed!"
}

# Execute main function with all arguments
main "$@"